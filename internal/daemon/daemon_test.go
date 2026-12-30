package daemon

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wimpysworld/gabe-station/internal/station"
)

func TestCoolingPreflight(t *testing.T) {
	const stock = `{"board":"BC-250","firmware":"P3.00","modified":false,
		"frequencyFix":"image","idleFix":"image","governor":"cyan","fanOwner":"firmware",
		"fanRPM":1800,"cpuC":50,"gpuC":56}`
	if c := assessCooling([]byte(stock)); c.Reason != "" {
		t.Fatalf("stock firmware refused: %s", c.Reason)
	}
	for _, fault := range []struct{ from, to, reason string }{
		{`"BC-250"`, `"unknown"`, "board"},
		{`"P3.00"`, `"unknown"`, "firmware"},
		{`"modified":false`, `"modified":true`, "modified"},
		{`"modified":false,`, "", "modifications unknown"},
		{`"frequencyFix":"image"`, `"frequencyFix":"firmware"`, "frequency"},
		{`"idleFix":"image"`, `"idleFix":"firmware"`, "idle"},
		{`"cyan"`, `"unknown"`, "governor"},
		{`"fanOwner":"firmware"`, `"fanOwner":"both"`, "fan owners"},
		{"1800", "0", "fan stopped"},
		{"1800", "null", "fan speed missing"},
		{"50,", "-50,", "temperature"},
		{"56}", "999}", "temperature"},
		{"56}", "null}", "temperature missing"},
		{"56}", "", "invalid sensor data"},
	} {
		data := strings.Replace(stock, fault.from, fault.to, 1)
		c := assessCooling([]byte(data))
		if !strings.Contains(c.Reason, fault.reason) {
			t.Errorf("replacing %s with %s: got %q, want a refusal about %s", fault.from, fault.to, c.Reason, fault.reason)
		}
	}
}

func TestSensorLabelsStayOutOfDiagnostics(t *testing.T) {
	c := assessCooling([]byte(`{"board":"private","governor":"private","reason":"private"}`))
	report, err := json.Marshal(c)
	if err != nil || strings.Contains(string(report), "private") {
		t.Fatalf("unsafe diagnostic: %s, %v", report, err)
	}
}

// fakeUnits stands in for systemd. A unit runs until the test finishes it.
type fakeUnits struct {
	mutex  sync.Mutex
	busy   map[string]bool
	starts int
}

func (f *fakeUnits) start(unit string, _ bool) error {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	f.busy[unit] = true
	f.starts++
	return nil
}

func (f *fakeUnits) state(unit string) (unitState, error) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	return unitState{busy: f.busy[unit], succeeded: true, progress: -1}, nil
}

func (f *fakeUnits) finish(unit string) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	f.busy[unit] = false
}

func newJobs(t *testing.T, units units, record string) *jobs {
	t.Helper()
	j := &jobs{
		units: units,
		operations: []operation{
			{name: "stage", unit: "stage"},
			{name: "profile", argument: "balanced", unit: "profile", restart: true},
			{name: "profile", argument: "safe", unit: "profile", restart: true},
			{name: "test", argument: "load", unit: "test"},
		},
		record:   record,
		result:   func(operation, bool) string { return "" },
		changed:  func() {},
		interval: time.Millisecond,
	}
	if err := j.recover(); err != nil {
		t.Fatal(err)
	}
	return j
}

func TestRacingRequestsStartOneOperation(t *testing.T) {
	units := &fakeUnits{busy: map[string]bool{}}
	j := newJobs(t, units, filepath.Join(t.TempDir(), "job.json"))

	const each = 20
	type answer struct {
		name, id string
		err      error
	}
	answers := make(chan answer)
	for range each {
		for name, argument := range map[string]string{"stage": "", "test": "load"} {
			go func() {
				id, err := j.request(name, argument, ready)
				answers <- answer{name, id, err}
			}()
		}
	}

	winner := map[string]string{}
	busy := 0
	for range 2 * each {
		a := <-answers
		switch {
		case errors.Is(a.err, errBusy):
			busy++
		case a.err != nil:
			t.Fatal(a.err)
		default:
			winner[a.name+" "+a.id] = a.id
		}
	}
	if units.starts != 1 || len(winner) != 1 || busy != each {
		t.Errorf("%d starts, jobs %v and %d busy answers", units.starts, winner, busy)
	}
}

func TestRestartedServiceKeepsTheRunningWriter(t *testing.T) {
	for _, op := range []operation{{name: "stage", unit: "stage"}, {name: "profile", argument: "safe", unit: "profile"}} {
		units := &fakeUnits{busy: map[string]bool{}}
		record := filepath.Join(t.TempDir(), "job.json")
		stopped := newJobs(t, units, record)
		stopped.interval = time.Hour
		id, err := stopped.request(op.name, op.argument, ready)
		if err != nil {
			t.Fatal(err)
		}

		restarted := newJobs(t, units, record)
		if again, err := restarted.request(op.name, op.argument, ready); err != nil || again != id {
			t.Errorf("%s: job %q, %v instead of job %q", op.name, again, err, id)
		}
		if _, err := restarted.request("test", "load", ready); !errors.Is(err, errBusy) {
			t.Errorf("%s: a second writer got %v", op.name, err)
		}
		if units.starts != 1 {
			t.Errorf("%s: %d starts", op.name, units.starts)
		}

		units.finish(op.unit)
		deadline := time.Now().Add(10 * time.Second)
		for restarted.snapshot().State != station.Done {
			if time.Now().After(deadline) {
				t.Fatalf("%s: the job did not finish: %+v", op.name, restarted.snapshot())
			}
			time.Sleep(time.Millisecond)
		}
	}
}

func TestRedact(t *testing.T) {
	const kept = "12:34:56 release 2.1.10 staged at 45% on 0000:01:00.0, kernel 7.2.4"
	private := []string{
		"player@example.org", "00:1a:7d:da:71:13", "192.168.1.20", "fe80::21a:7dff:feda:7113", "2001:db8::1",
		"9f3c1e0a5b7d4c2f8e6a1b3c5d7e9f01", "4c4c4544-0042-3510-8052-b4c04f4e4d31",
		"76561198000000001", "[U:1:39734273]", "My Home Network", "S4EWNX0R123456",
	}
	report := redact(kept+"\n"+strings.Join(private, "\n")+"\nlease 192.168.1.20/24, peer 192.168.1.1: up, gateway fe80::1: up", []string{"My Home", "My Home Network", "S4EWNX0R123456"})
	for _, text := range append(private, "192.168.1.1", "fe80::1", "Network") {
		if strings.Contains(report, text) {
			t.Errorf("the report contains %q", text)
		}
	}
	if !strings.Contains(report, kept) {
		t.Errorf("the report lost harmless text:\n%s", report)
	}
}
