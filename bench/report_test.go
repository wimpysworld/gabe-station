package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func reportFile(t *testing.T, dir, name string, records ...any) string {
	t.Helper()
	var data strings.Builder
	for _, record := range records {
		if err := json.NewEncoder(&data).Encode(record); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(data.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func renderReport(t *testing.T, args ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "report.html")
	if err := run(append([]string{"report", "-out", path}, args...)); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestReportKeepsFailuresAndPhysicalGaps(t *testing.T) {
	var args []string
	for _, name := range []string{"failed", "complete", "partial", "physical"} {
		dir := t.TempDir()
		args = append(args, "-run", dir)
		c := inventory{
			SchemaVersion: 1, Board: "blue", Run: name, Source: "simulated", Simulated: new(true),
			CapturedAt: time.Now().UTC(), ImageSHA256: new(strings.Repeat("a", 64)), Release: new("1"),
		}
		if name == "physical" {
			c.Source, c.Simulated = "physical", new(false)
		}
		reportFile(t, dir, "inventory.json", c)
		if name == "physical" || name == "partial" {
			continue
		}
		o := observation{Capture: c, ObservedAt: c.CapturedAt, Event: "cold-boot", Result: "hang"}
		var events []any
		if name == "failed" {
			events = append(events, o)
		}
		o.Result, o.Save, o.Duration = "returned", "intact", 20*time.Second
		for range 50 {
			events = append(events, o)
		}
		o.Event = "round-trip"
		for range 20 {
			events = append(events, o)
		}
		o.Event, o.Result, o.Duration = "mixed-load", "complete", 8*time.Hour
		reportFile(t, dir, "observations.jsonl", append(events, o)...)
	}
	runs := strings.Split(renderReport(t, args...), "</article>")
	if len(runs) != 5 || !strings.Contains(runs[0], "simulated · FAIL") || !strings.Contains(runs[0], "hang") ||
		!strings.Contains(runs[1], "simulated · PASS") || !strings.Contains(runs[2], "simulated · INCOMPLETE") {
		t.Fatal("lost a failure or combined series")
	}
	for _, series := range runs[:4] {
		if !strings.Contains(series, "Physical acceptance: NOT RUN") {
			t.Fatal("inferred physical acceptance")
		}
	}
}

func TestReportRechecksReplayConditions(t *testing.T) {
	dir := t.TempDir()
	c := inventory{
		SchemaVersion: 1, Board: "blue", Run: "trial", Source: "simulated", Simulated: new(true),
		CapturedAt: time.Now().UTC(), ImageSHA256: new(strings.Repeat("a", 64)), Release: new("1"),
		Profile: new("safe"), Kernel: new("6"), Mesa: new("26"), BIOS: new("P3.00"), LinuxFirmware: new("20261224"),
	}
	reportFile(t, dir, "inventory.json", c)
	b := benchmarkResult{
		Capture: c, Comparison: "matched", FrameMS: []float64{10},
		Stats: &frameStats{Method: "export", AverageFPS: 100, Low1FPS: 100, MedianMS: 10, P95MS: 10, P99MS: 10},
	}
	b.Replay.conditions = conditions{
		Hardware: "fixture", Game: "demo", GameBuild: "1", SteamBranch: "stable", SteamBuild: "2",
		Renderer: "dxvk", Proton: "10", Route: "bridge", DurationSeconds: new(0.01), Resolution: "1920x1080",
		RefreshHz: new(60.0), Preset: "high", Scaling: "100%", FrameCap: "off", Sync: "off", Cooling: "fan",
		AmbientC: new(21.0), PowerLimitW: new(120.0), Meter: "A", FrameSource: "export",
		ClockMethod: "mean", TemperatureMethod: "peak", PowerMethod: "meter",
	}
	first := reportFile(t, dir, "one.json", b)
	b.Replay.AmbientC = new(30.0)
	warm := reportFile(t, dir, "warm.json", b)
	b.Replay.AmbientC, b.Replay.MeanWallW = new(21.0), new(83.0)
	last := reportFile(t, dir, "three.json", b)
	html := renderReport(t, "-run", dir, "-result", first, "-result", warm, "-result", last)
	group, rest, _ := strings.Cut(html, "</table>")
	if !strings.Contains(group, "Result 1") || !strings.Contains(group, "Result 3") ||
		strings.Contains(group, "Result 2") || !strings.Contains(rest, "Result 2") ||
		!strings.Contains(group, "83 / unknown") {
		t.Fatal("compared incompatible replays or lost an individual measurement")
	}
}

func TestReportRejectsAmbiguousResult(t *testing.T) {
	failed, empty := t.TempDir(), t.TempDir()
	c := inventory{SchemaVersion: 1, Board: "blue", Run: "trial", Source: "simulated", CapturedAt: time.Now().UTC()}
	reportFile(t, failed, "inventory.json", c)
	reportFile(t, empty, "inventory.json", c)
	reportFile(t, failed, "observations.jsonl", observation{Capture: c, ObservedAt: c.CapturedAt, Event: "cold-boot", Result: "hang"})
	b := benchmarkResult{Capture: c}
	b.Replay.Renderer = "vulkan"
	result := reportFile(t, empty, "result.json", b)
	out := filepath.Join(empty, "report.html")
	if err := run([]string{"report", "-run", failed, "-run", empty, "-result", result, "-out", out}); err == nil {
		t.Fatal("accepted a result matching two different logs")
	}
	if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no report, got %v", err)
	}
}

func TestReportOmitsPrivateText(t *testing.T) {
	dir := recordedRun(t)
	log, err := readLog(dir)
	if err != nil {
		t.Fatal(err)
	}
	log.Capture.Review = "player@example.org"
	reportFile(t, dir, "inventory.json", log.Capture)
	b := benchmarkResult{Capture: log.Capture, Baseline: "/home/player/private.json"}
	b.Replay.Renderer, b.Replay.Game, b.Replay.FrameSource = "vulkan", "<script>alert(1)</script>", "S4EWNX0R123456"
	path := reportFile(t, dir, "player.json", b)
	html := renderReport(t, "-run", dir, "-result", path)
	for _, private := range []string{"<script", "player", "S4EWNX0R123456", dir} {
		if strings.Contains(html, private) {
			t.Errorf("report exposed %q", private)
		}
	}
}
