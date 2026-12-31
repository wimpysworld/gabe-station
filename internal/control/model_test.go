package control

import (
	"errors"
	"image"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/wimpysworld/gabe-station/internal/station"
)

type fakeService struct {
	status station.Status
	err    error
	calls  int
}

func (s *fakeService) Status() (station.Status, error) {
	if s.err != nil {
		return station.Status{}, s.err
	}
	return s.status, nil
}

func (s *fakeService) Call(method string, args ...string) (string, error) {
	s.calls++
	if method == "Qualify" && len(args) == 1 && args[0] == "confirm" {
		s.status.Qualification = &station.Qualification{Phase: "pending"}
	}
	if method == "Stage" {
		s.status.Job = &station.Job{ID: "42", Operation: "stage", State: station.Running, Progress: -1}
		return s.status.Job.ID, nil
	}
	return "", nil
}

func start(s *fakeService) (*Model, func()) {
	m := New(s)
	now := time.Now()
	poll := func() {
		now = now.Add(time.Second)
		m.Update(now)
		synctest.Wait()
		m.Update(now)
	}
	poll()
	return m, poll
}

func TestOverviewDistinguishesMissingReadings(t *testing.T) {
	s := station.Status{Release: "1"}
	missing := s.Summary()
	if missing.Boot != "Unavailable" || missing.Storage != "Unavailable" || missing.FailedUnits != "Unavailable" {
		t.Fatalf("missing readings look conclusive: %+v", missing)
	}

	s.Next = "1"
	s.Storage = &station.Storage{TotalBytes: 2 << 30, AvailableBytes: 4096}
	s.FailedUnits = new(uint32)
	normal := s.Summary()
	if normal.Boot != "Confirmed" || normal.FailedUnits != "0" || !strings.Contains(normal.Storage, "KiB free") {
		t.Fatalf("usable space or zero failures lost: %+v", normal)
	}
	s.Storage.AvailableBytes = 0
	if full := s.Summary(); !strings.HasPrefix(full.Storage, "0 B free") || full.Advice == normal.Advice {
		t.Fatalf("full disk not reported: %+v", full)
	}
	s.Storage.AvailableBytes = 4096
	s.Trial = true
	if trial := s.Summary(); trial.Boot != "On trial" || trial.Advice == normal.Advice {
		t.Fatalf("trial appears confirmed: %+v", trial)
	}
	s.Trial = false
	*s.FailedUnits = 2
	if fault := s.Summary(); fault.FailedUnits != "2" || fault.Advice == normal.Advice {
		t.Fatalf("failed units not reported: %+v", fault)
	}
}

func TestControllerReachesEveryPage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, size := range []image.Point{{X: 1280, Y: 720}, {X: 1920, Y: 1080}, {X: 3840, Y: 2160}} {
			m, _ := start(&fakeService{status: station.Status{
				Previous: "1", Release: "2", Next: "3",
				Profiles: map[string]string{"safe": "", "balanced": ""},
				Tests:    map[string]string{"memory": "", "load": "", "disk": ""},
			}})
			visible := func(area image.Rectangle) {
				t.Helper()
				r := m.Bounds(size.X, size.Y)
				if r.Empty() || !r.In(area) {
					t.Fatalf("page %v, menu %t, focus %d: %v outside %v", m.Page, m.Menu, m.Focus, r, area)
				}
			}
			screen := image.Rectangle{Max: size}
			panel := PanelBounds(size.X, size.Y).Intersect(screen)
			for index, rows := range []int{Overview: 1, Updates: 3, Recovery: 1, Hardware: 5, Diagnostics: 1} {
				page := Page(index)
				visible(screen)
				m.Input(Select)
				if m.Menu || m.Page != page {
					t.Fatalf("cannot enter page %v at %v", page, size)
				}
				for i := range rows {
					if i > 0 {
						m.Input(Down)
					}
					if m.Focus != i {
						t.Fatalf("page %v: cannot reach row %d at %v", page, i, size)
					}
					visible(panel)
				}
				m.Input(Back)
				if !m.Menu || m.Page != page {
					t.Fatalf("back lost page %v at %v", page, size)
				}
				m.Input(Down)
			}
		}
	})
}

func startStage(t *testing.T) (*Model, *fakeService, func()) {
	t.Helper()
	s := &fakeService{status: station.Status{Release: "1", Next: "1"}}
	m, poll := start(s)
	for _, button := range []Button{Down, Select, Down, Select, Right, Select} {
		m.Input(button)
	}
	poll()
	if job := m.Status.Job; job == nil || job.State != station.Running || job.Progress != -1 {
		t.Fatalf("expected staging with unknown progress, got %+v", job)
	}
	return m, s, poll
}

func TestControllerReconnectKeepsStaging(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, s, poll := startStage(t)
		focus := m.Focus
		m.SetConnected(false)
		if m.Connected || m.Status.Job == nil || m.Focus != focus {
			t.Fatal("controller removal lost staging state or was not detected")
		}
		s.status.Job = &station.Job{ID: "42", Operation: "stage", State: station.Running, Progress: 60}
		poll()
		m.SetConnected(true)
		poll()
		if !m.Connected || m.Menu || m.Page != Updates || m.Focus != focus || m.Actions[m.Focus].Method != "Stage" {
			t.Fatalf("lost staging focus: page %v, row %d", m.Page, m.Focus)
		}
		if job := m.Status.Job; job == nil || *job != *s.status.Job || s.calls != 1 {
			t.Fatalf("reconnected with job %+v and requests %v", job, s.calls)
		}
	})
}

func TestServiceReconnectShowsStagingFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, s, poll := startStage(t)
		s.err = errors.New("service unavailable")
		poll()
		if m.Online {
			t.Fatal("service still appears online")
		}
		s.err = nil
		s.status.Job = &station.Job{ID: "42", Operation: "stage", State: station.Failed, Result: "disk full"}
		poll()
		if job := m.Status.Job; !m.Online || m.Err != nil || job == nil || *job != *s.status.Job || s.calls != 1 {
			t.Fatalf("reconnected with job %+v, error %v and requests %v", job, m.Err, s.calls)
		}
	})
}

func TestRestartNeedsConsentForCurrentRelease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &fakeService{status: station.Status{Release: "1", Next: "2"}}
		m, poll := start(s)
		for _, button := range []Button{Down, Select, Down, Down, Select} {
			m.Input(button)
		}
		if m.Confirm == nil || m.Confirm.Method != "Restart" || m.Accept {
			t.Fatal("restart did not offer cancellation first")
		}
		m.Input(Select)
		poll()
		if m.Confirm != nil || s.calls != 0 {
			t.Fatalf("cancellation left prompt %+v and requests %v", m.Confirm, s.calls)
		}
		m.Input(Select)
		m.Input(Right)
		if m.Confirm == nil || m.Confirm.Argument != "2" || !m.Accept {
			t.Fatal("cannot confirm a restart into release 2")
		}
		s.status.Next = "3"
		poll()
		m.Input(Select)
		poll()
		if m.Status.Next != "3" || s.calls != 0 {
			t.Fatalf("after release change: next %q, requests %v", m.Status.Next, s.calls)
		}
	})
}

func TestQualificationNeedsConsent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &fakeService{status: station.Status{
			Release: "1", Next: "1", Qualification: &station.Qualification{Phase: "idle"},
		}}
		m, poll := start(s)
		for _, button := range []Button{Down, Down, Down, Select, Select} {
			m.Input(button)
		}
		if m.Confirm == nil || m.Accept {
			t.Fatal("qualification did not offer cancellation first")
		}
		m.Input(Select)
		poll()
		if m.Confirm != nil || s.calls != 0 {
			t.Fatalf("cancellation left prompt %+v and requests %v", m.Confirm, s.calls)
		}
		m.Input(Select)
		m.Input(Right)
		m.Input(Select)
		poll()
		poll()
		if m.Status.Qualification.Phase != "pending" || s.calls != 1 {
			t.Fatalf("after consent: qualification %+v and requests %v", m.Status.Qualification, s.calls)
		}
	})
}
