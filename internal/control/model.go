// Package control handles controller navigation and requests to gabe-stationd.
package control

import (
	"maps"
	"slices"
	"time"

	"github.com/wimpysworld/gabe-station/internal/station"
)

type Page int

const (
	Overview Page = iota
	Updates
	Recovery
	Hardware
	Diagnostics
	Cooling
	Graphics
)

func (p Page) String() string {
	return [...]string{"Overview", "Updates", "Recovery", "Hardware", "Diagnostics", "Cooling", "Graphics"}[p]
}

type Button int

const (
	Up Button = iota
	Down
	Left
	Right
	Select
	Back
)

type Action struct {
	Method, Argument   string
	Label, Description string
	Disabled           bool
}

type Model struct {
	Page      Page
	Menu      bool
	Focus     int
	Actions   []Action
	Confirm   *Action
	Accept    bool
	Connected bool

	Online bool
	Busy   bool
	Status station.Status
	Err    error
	Report string

	client     Client
	pending    <-chan reply
	poll       time.Time
	queued     Action
	queuedPage Page
	jobID      string
}

// New uses the system bus when client is nil.
func New(client Client) *Model {
	return &Model{client: client, Menu: true, Connected: true}
}

func (m *Model) SetConnected(connected bool) {
	m.Connected = connected
}

func (m *Model) LastPage() Page {
	if m.Status.Graphics != nil {
		return Graphics
	}
	if m.Status.Cooling != nil {
		return Cooling
	}
	return Diagnostics
}

func (m *Model) actions(page Page) []Action {
	s := m.Status
	blocked := !m.Online || (s.Job != nil && s.Job.State == station.Running) ||
		(s.Qualification != nil && s.Qualification.Busy())
	switch page {
	case Updates:
		restart := "No next release is available."
		if s.Next != "" {
			restart = "Restart now into release " + s.Next + "."
		}
		return []Action{
			{"Check", "", "Check for updates", "Look for a newer release.", blocked},
			{"Stage", "", "Stage update", "Install the newest release in the free slot without restarting.", blocked},
			{"Restart", s.Next, "Restart console", restart, blocked || s.Next == ""},
		}
	case Recovery:
		rollback := "No previous release is available."
		if s.Previous != "" {
			rollback = "Start release " + s.Previous + " at the next restart."
		}
		return []Action{
			{"Rollback", s.Previous, "Schedule rollback", rollback, blocked || s.Previous == ""},
		}
	case Hardware:
		locked := blocked || s.Trial || (s.Cooling != nil && s.Cooling.Locked)
		powerOff := s.CPU != nil && s.CPU.PowerOffRequired
		fault := powerOff || (s.Cooling != nil && s.Cooling.Reason != "")
		var actions []Action
		for _, name := range slices.Sorted(maps.Keys(s.Profiles)) {
			actions = append(actions, Action{"SetProfile", name, "Apply profile: " + name, s.Profiles[name], locked || (fault && name != "safe")})
		}
		if s.Qualification != nil {
			description := "Restart once to test eight simulated CPU cores under load."
			releaseChange := s.Next == "" || s.Next != s.Release
			switch {
			case powerOff:
				description = "After a full power-off, hold Space at startup and choose (Safe)."
			case s.Qualification.Busy():
				description = "Wait for the current operation to finish."
			case releaseChange:
				description = "The next start must use the running release."
			case s.CPU != nil && s.CPU.Active == 6:
				description = "Restart once to enable eight simulated CPU cores instead of six."
			}
			actions = append(actions, Action{"Qualify", "confirm", "Qualify profile: balanced", description, locked || fault || releaseChange})
		}
		for _, name := range slices.Sorted(maps.Keys(s.Tests)) {
			actions = append(actions, Action{"RunTest", name, "Run test: " + name, s.Tests[name], locked || fault})
		}
		return actions
	}
	return nil
}

func (m *Model) refreshActions() {
	if m.Page > m.LastPage() {
		m.Page, m.Menu = Hardware, true
	}
	m.Actions = m.actions(m.Page)
	m.Focus = max(0, min(m.Focus, len(m.Actions)-1))
	if m.Confirm != nil && !slices.Contains(m.Actions, *m.Confirm) {
		m.Confirm = nil
	}
}

func (m *Model) Input(button Button) {
	if m.Confirm != nil {
		switch button {
		case Left, Up:
			m.Accept = false
		case Right, Down:
			m.Accept = true
		case Select, Back:
			if button == Select && m.Accept {
				m.submit(*m.Confirm)
			}
			m.Confirm = nil
		}
		return
	}
	if m.Menu {
		switch button {
		case Up:
			m.Page = max(Overview, m.Page-1)
		case Down:
			m.Page = min(m.LastPage(), m.Page+1)
		case Right, Select:
			m.Menu = false
			if m.Page == Diagnostics {
				m.submit(Action{Method: "Diagnostics"})
			}
			return
		}
		m.Focus = 0
		m.Actions = m.actions(m.Page)
		return
	}
	switch button {
	case Back, Left:
		m.Menu = true
	case Up:
		m.Focus = max(0, m.Focus-1)
	case Down:
		if m.Focus+1 < len(m.Actions) {
			m.Focus++
		}
	case Select:
		if m.Page == Diagnostics {
			m.submit(Action{Method: "Diagnostics"})
		} else if len(m.Actions) > 0 && !m.Busy {
			action := m.Actions[m.Focus]
			if action.Disabled {
				return
			}
			if action.Method == "Check" {
				m.submit(action)
			} else {
				m.Confirm, m.Accept = &action, false
			}
		}
	}
}
