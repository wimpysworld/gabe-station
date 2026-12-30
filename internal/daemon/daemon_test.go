package daemon

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/wimpysworld/gabe-station/internal/station"
)

const stock = `{"board":"BC-250","firmware":"P3.00","modified":false,
		"eightCoreFirmware":true,"afterUnlock":{"coreMask":255,"physicalCores":8,"smuBytes":136},
		"core3Answer":34360000512,"core7Answer":68720001024,"combinedAnswer":309240004608,
		"coreMask":119,"physicalCores":6,"smuBytes":116,
		"frequencyFix":"image","idleFix":"image","governor":"cyan","fanOwner":"firmware",
		"fanRPM":1800,"cpuC":50,"gpuC":56}`

func TestCoolingPreflight(t *testing.T) {
	if c := assessCooling([]byte(stock), false); c.Reason != "" {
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
		c := assessCooling([]byte(data), false)
		if !strings.Contains(c.Reason, fault.reason) {
			t.Errorf("replacing %s with %s: got %q, want a refusal about %s", fault.from, fault.to, c.Reason, fault.reason)
		}
		switch fault.reason {
		case "board", "firmware", "modified", "modifications unknown":
			if c.CPUC != nil || c.GPUC != nil {
				t.Errorf("%s exposed untrusted temperatures", c.Reason)
			}
		case "fan stopped":
			if c.CPUC == nil || c.GPUC == nil {
				t.Errorf("%s hid trusted temperatures", c.Reason)
			}
		}
	}
}

func TestSensorLabelsStayOutOfDiagnostics(t *testing.T) {
	c := assessCooling([]byte(`{"board":"private","governor":"private","reason":"private"}`), false)
	report, err := json.Marshal(c)
	if err != nil || strings.Contains(string(report), "private") {
		t.Fatalf("unsafe diagnostic: %s, %v", report, err)
	}
}

const nextBoot = "8acc029e-7a5e-4344-be70-10b64c5a1305"

func newJournal(t *testing.T) Journal {
	sensors := assessCooling([]byte(stock), false)
	sensors.Graphics = graphicsFixture()
	return Journal{
		path:   filepath.Join(t.TempDir(), "selected"),
		owner:  os.Geteuid(),
		launch: "d514447e-4b4d-4b34-801f-ce889e4590ae",
		boot:   "d0614411-0c34-4461-af82-c5ac59c6288d",
		identity: vmIdentity{
			Board:    "3dbc6342-f0a7-433b-aa5b-263e3627b882",
			Firmware: "P3.00", Driver: "vm-1", Test: "load-3",
			Factory: sensors.Graphics.factory(),
		},
		sensors: sensors,
	}
}

func TestEightCoreFirmwareRequired(t *testing.T) {
	j := newJournal(t)
	j.sensors.EightCoreFirmware = false
	if j.Start() == nil || j.Status().Busy() {
		t.Fatal("P3.00 alone authorised the unlock")
	}
}

func TestIncompatibleTelemetryCannotStartTrial(t *testing.T) {
	for _, fault := range []struct{ from, to string }{
		{`"physicalCores":8`, `"physicalCores":6`},
		{`"coreMask":255`, `"coreMask":127`},
		{`"smuBytes":136`, `"smuBytes":116`},
	} {
		j := newJournal(t)
		if err := j.Start(); err != nil {
			t.Fatal(err)
		}
		j.boot = nextBoot
		j.sensors = assessCooling([]byte(strings.Replace(stock, fault.from, fault.to, 1)), false)
		j.sensors.Graphics = graphicsFixture()
		if name, err := j.Boot(); err != nil || name != safeProfile || j.Status().Phase != "failed" {
			t.Fatalf("accepted %s: %s, %v, %+v", fault.to, name, err, j.Status())
		}
		if j.sensors.CPUC != nil || j.sensors.GPUC != nil || !j.cpu(j.Status()).PowerOffRequired {
			t.Fatalf("trusted incompatible readings for %s: %+v", fault.to, j.sensors)
		}
	}
}

func TestWrongAnswerRevokesConsent(t *testing.T) {
	for _, answer := range []string{"core3Answer", "core7Answer", "combinedAnswer"} {
		j := newJournal(t)
		if err := j.Start(); err != nil {
			t.Fatal(err)
		}
		j.boot = nextBoot
		if name, err := j.Boot(); err != nil || name != "balanced" {
			t.Fatalf("planned boot: %s, %v", name, err)
		}
		switch answer {
		case "core3Answer":
			j.sensors.Core3Answer++
		case "core7Answer":
			j.sensors.Core7Answer++
		case "combinedAnswer":
			j.sensors.CombinedAnswer++
		}
		if j.Passed() == nil || j.Status().LastPass != safeProfile || !errors.Is(j.Start(), powerOff) {
			t.Fatalf("incorrect %s: %+v", answer, j.Status())
		}
	}
}

func TestSafeCannotSwitchOffUnlockedCores(t *testing.T) {
	j := newJournal(t)
	if err := j.Start(); err != nil {
		t.Fatal(err)
	}
	j.boot = nextBoot
	if _, err := j.Boot(); err != nil {
		t.Fatal(err)
	}
	if err := j.Passed(); err != nil {
		t.Fatal(err)
	}
	if err := j.Select(safeProfile); err != nil {
		t.Fatal(err)
	}
	if cpu := j.cpu(j.Status()); cpu.Active != 8 || cpu.Qualified || !cpu.PowerOffRequired {
		t.Fatalf("safe hid the need to power off: %+v", cpu)
	}
}

func TestInvalidRecordsCannotStartExperiments(t *testing.T) {
	j := newJournal(t)
	if err := j.Start(); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(filepath.Dir(j.path))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	data, err := root.ReadFile("selected")
	if err != nil {
		t.Fatal(err)
	}
	j.boot = nextBoot
	for _, change := range []struct{ from, to string }{
		{string(data), "balanced\n"},
		{"{", `{"phase":"pending",`},
		{`"consent":true`, `"consent":false`},
		{`"version":1`, `"version":2`},
		{"balanced", "../balanced"},
		{"safe", "unknown"},
		{"pending", "running"},
		{"pending", strings.Repeat("x", maxRecordBytes+1)},
		{`"attempts":0`, `"attempts":2`},
	} {
		damaged := strings.Replace(string(data), change.from, change.to, 1)
		if err := root.WriteFile("selected", []byte(damaged), 0o600); err != nil {
			t.Fatal(err)
		}
		if name, err := j.Boot(); err != nil || name != safeProfile || j.Status().Reason != "invalid record" {
			t.Fatalf("replacing %q: %s, %v, %+v", change.from, name, err, j.Status())
		}
	}
}

func TestGraphicsPassCannotChangeOnReplay(t *testing.T) {
	for _, fault := range []string{"mask", "balanced", "performance", "trial"} {
		t.Run(fault, func(t *testing.T) {
			j := newJournal(t)
			if err := j.Start(); err != nil {
				t.Fatal(err)
			}
			j.boot = nextBoot
			if _, err := j.Boot(); err != nil {
				t.Fatal(err)
			}
			if err := j.Passed(); err != nil {
				t.Fatal(err)
			}
			switch fault {
			case "mask":
				r := j.current()
				r.Graphics.Balanced.Mask = r.Graphics.Performance.Mask
				data, err := json.Marshal(r)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(j.path, data, 0o600); err != nil {
					t.Fatal(err)
				}
			case "balanced":
				j.sensors.Graphics.Balanced.FrameUS++
			case "performance":
				j.sensors.Graphics.Performance.FrameUS++
			case "trial":
				j.sensors.Graphics.Trial.FrameUS++
			}
			if profile, err := j.Boot(); err != nil || profile != safeProfile || j.Status().Phase != "failed" || !errors.Is(j.Start(), powerOff) {
				t.Fatalf("replayed inconsistent evidence: %s, %v, %+v", profile, err, j.Status())
			}
		})
	}
}

func TestAllExclusionsSurviveReplay(t *testing.T) {
	j := newJournal(t)
	j.identity.Driver, j.identity.Test = strings.Repeat("d", 64), strings.Repeat("t", 64)
	g := &j.sensors.Graphics
	for i := range g.Pairs {
		g.Pairs[i].Enumerated = nil
	}
	g.Safe.FrameUS = 1000000
	g.Trial = replayBoot(12, g.Factory, 1000000)
	if err := j.Start(); err != nil {
		t.Fatal(err)
	}
	j.boot = nextBoot
	if _, err := j.Boot(); err != nil {
		t.Fatal(err)
	}
	if err := j.Passed(); err != nil {
		t.Fatal(err)
	}
	if _, err := j.Boot(); err != nil {
		t.Fatal(err)
	}
	if err := j.Applied(); err != nil {
		t.Fatal(err)
	}
	if r := j.current(); r.Phase != "passed" || r.Graphics.Active != 24 || len(r.Graphics.Excluded) != 8 {
		t.Fatalf("lost exclusions on replay: %+v", r)
	}
}

func TestJournalRequiresPrivateFileAndOwner(t *testing.T) {
	j := newJournal(t)
	if err := j.Start(); err != nil {
		t.Fatal(err)
	}
	j.owner++
	if j.Status().Busy() {
		t.Fatal("accepted another user's consent")
	}
	j.owner--
	if err := os.Chmod(j.path, 0o644); err != nil {
		t.Fatal(err)
	}
	if j.Status().Busy() {
		t.Fatal("accepted a shared journal")
	}
}

func TestMovedOrInterruptedTrialCannotResume(t *testing.T) {
	for _, fault := range []string{"board", "firmware", "driver", "test", "factory", "launch", "same boot", "cooling", "power cut"} {
		t.Run(fault, func(t *testing.T) {
			j := newJournal(t)
			if err := j.Start(); err != nil {
				t.Fatal(err)
			}
			original := j
			j.boot = nextBoot
			attempts := 0
			switch fault {
			case "board":
				j.identity.Board = "0db9aa00-264e-4798-8b4b-881d82ec7700"
			case "firmware":
				j.identity.Firmware = "unknown"
			case "driver":
				j.identity.Driver = "vm-2"
			case "test":
				j.identity.Test = "load-1"
			case "factory":
				j.identity.Factory = [4]int{11, 13, 14, 19}
			case "launch":
				j.launch = "81d0e49a-1b53-4463-be6e-1970230c8947"
			case "same boot":
				j.boot = original.boot
			case "cooling":
				j.sensors.Reason = "fan stopped"
			case "power cut":
				if name, err := j.Boot(); err != nil || name != "balanced" {
					t.Fatalf("planned boot: %s, %v", name, err)
				}
				attempts = 1
				j.boot = original.boot
				if j.Passed() == nil {
					t.Fatal("a different boot could promote an interrupted trial")
				}
			}
			original.boot = nextBoot
			for _, current := range []Journal{j, original} {
				name, err := current.Boot()
				q := current.Status()
				if err != nil || name != safeProfile || q.Phase != "failed" || q.Attempts != attempts {
					t.Fatalf("recovery: %s, %v, %+v", name, err, q)
				}
			}
		})
	}
}

func TestFailedJournalWriteRevokesReboot(t *testing.T) {
	// Run without the parent test log, which also needs to write during Boot.
	if os.Getenv("GABE_TEST_LIMIT_WRITES") != "1" {
		cmd := exec.CommandContext(t.Context(), "/proc/self/exe", "-test.run=^TestFailedJournalWriteRevokesReboot$")
		cmd.Env = append(os.Environ(), "GABE_TEST_LIMIT_WRITES=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("journal subprocess: %v\n%s", err, out)
		}
		return
	}

	j := newJournal(t)
	refused := newJournal(t)
	for _, current := range []Journal{j, refused} {
		if err := current.Start(); err != nil {
			t.Fatal(err)
		}
	}
	j.boot = nextBoot

	// Limit writes during the transitions. The process can still unlink the old record.
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Max: limit.Max}); err != nil {
		t.Fatal(err)
	}
	name, err := j.Boot()
	resetErr := refused.Reset("restart failed")
	if restoreErr := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit); restoreErr != nil {
		t.Fatal(restoreErr)
	}
	if !errors.Is(err, syscall.EFBIG) || !errors.Is(resetErr, syscall.EFBIG) || name != safeProfile {
		t.Fatalf("failed write: boot %s, %v, reset %v", name, err, resetErr)
	}
	for _, current := range []Journal{j, refused} {
		current.boot = "a86ffa7e-dbbe-4e9e-b3a6-458e778f6a4a"
		if name, err := current.Boot(); err != nil || name != safeProfile {
			t.Fatalf("retried after a failed commit: %s, %v", name, err)
		}
	}
}

func TestOnlySuccessfulTrialChangesLastPass(t *testing.T) {
	j := newJournal(t)
	if err := j.Start(); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(j.Select("balanced"), errBusy) || j.Passed() == nil {
		t.Fatal("pending trial could be overwritten or promoted")
	}
	j.boot = nextBoot
	if name, err := j.Boot(); err != nil || name != "balanced" {
		t.Fatalf("planned boot: %s, %v", name, err)
	}
	if err := j.Applied(); err != nil || j.Status().LastPass != safeProfile || !j.Status().Busy() {
		t.Fatalf("before load: %v, %+v", err, j.Status())
	}
	if err := j.Passed(); err != nil {
		t.Fatal(err)
	}
	if _, err := j.Boot(); err != nil {
		t.Fatal(err)
	}
	if err := j.Applied(); err != nil || j.Status().Phase != "passed" {
		t.Fatalf("lost result on replay: %v, %+v", err, j.Status())
	}
	if err := j.Select("balanced"); err != nil || j.Passed() == nil {
		t.Fatalf("manual selection granted a pass: %v", err)
	}
	if err := j.Applied(); err != nil || j.Status().Phase != "selected" {
		t.Fatalf("manual selection: %v, %+v", err, j.Status())
	}
	if name, err := j.Boot(); err != nil || name != "balanced" {
		t.Fatalf("replay: %s, %v", name, err)
	}
	if name, err := j.Boot(); err != nil || name != safeProfile || j.Status().LastPass != "balanced" {
		t.Fatalf("interrupted replay: %s, %v, %+v", name, err, j.Status())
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
