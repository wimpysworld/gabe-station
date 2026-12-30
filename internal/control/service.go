package control

import (
	"errors"
	"slices"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/wimpysworld/gabe-station/internal/station"
)

type Client interface {
	Status() (station.Status, error)
	Call(method string, arguments ...string) (string, error)
}

type reply struct {
	method    string
	answer    string
	callErr   error
	status    station.Status
	statusErr error
}

func (m *Model) submit(action Action) {
	if m.Online && !m.Busy {
		m.queued, m.queuedPage = action, m.Page
		m.Busy, m.Err = true, nil
	}
}

// Update collects replies and starts at most one request. Only status reads
// repeat, even when the service stops before it acknowledges a request.
func (m *Model) Update(now time.Time) bool {
	fresh := false
	if m.pending != nil {
		select {
		case r := <-m.pending:
			m.pending = nil
			m.poll = now.Add(500 * time.Millisecond)
			m.receive(r)
			fresh = true
		default:
			return false
		}
	}
	if m.queued.Method != "" || !now.Before(m.poll) {
		done := make(chan reply, 1)
		m.pending = done
		go func(a Action) { done <- m.request(a) }(m.queued)
		m.queued = Action{}
	}
	return fresh
}

// Only this worker touches the client. A service restart does not close the bus.
func (m *Model) request(a Action) reply {
	if m.client == nil {
		client, err := station.Connect()
		if err != nil {
			return reply{statusErr: err}
		}
		m.client = client
	}
	r := reply{method: a.Method}
	switch a.Method {
	case "Restart", "Qualify", "SetProfile", "RunTest":
		r.answer, r.callErr = m.client.Call(a.Method, a.Argument)
	case "Check", "Stage", "Rollback", "Diagnostics":
		r.answer, r.callErr = m.client.Call(a.Method)
	}
	r.status, r.statusErr = m.client.Status()
	if errors.Is(r.statusErr, dbus.ErrClosed) {
		m.client = nil
	}
	return r
}

func (m *Model) receive(r reply) {
	if r.method != "" {
		m.Busy = false
		switch {
		case r.callErr != nil:
			m.Err = r.callErr
		case r.method == "Diagnostics":
			m.Report = r.answer
		case r.method != "Restart" && r.method != "Qualify":
			m.jobID = r.answer
		}
	}
	if r.statusErr != nil {
		m.Online, m.Err = false, r.statusErr
		m.queued, m.Busy = Action{}, false
		m.refreshActions()
		return
	}
	if !m.Online {
		m.Err = nil
	}
	m.Online, m.Status = true, r.status
	job := r.status.Job
	if m.jobID != "" && (job == nil || job.ID != m.jobID) {
		m.Err = errors.New("another job has replaced this one")
	}
	m.jobID = ""
	if job != nil && job.State == station.Running {
		m.jobID = job.ID
	}
	m.refreshActions()
	// A poll started before confirmation can change the target of a queued action.
	if m.Busy && m.queuedPage != Diagnostics && !slices.Contains(m.actions(m.queuedPage), m.queued) {
		m.queued, m.Busy = Action{}, false
		m.Err = errors.New("the operation changed, please confirm again")
	}
}
