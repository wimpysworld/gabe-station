package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBenchmarkSlowTail(t *testing.T) {
	dir := recordedRun(t)
	input := filepath.Join(dir, "replay.json")
	frames := filepath.Join(dir, "frames.ms")
	out := filepath.Join(dir, "result.json")
	if err := os.WriteFile(input, []byte(`{"renderer":"dxvk","frameSource":"test export"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	samples := "60\n" + strings.Repeat("10\n", 190) + strings.Repeat("20\n", 8) + "40\n"
	if err := os.WriteFile(frames, []byte(samples), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"benchmark", "-run", dir, "-input", input, "-frames", frames, "-out", out}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var result benchmarkResult
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	s := result.Stats
	if s == nil || s.AverageFPS != 200000.0/2160 || s.Low1FPS != 20 || s.MedianMS != 10 || s.P95MS != 10 || s.P99MS != 20 {
		t.Fatalf("frame statistics: %+v", s)
	}
	if len(result.FrameMS) != 200 || result.FrameMS[0] != 60 || result.FrameMS[199] != 40 {
		t.Fatal("lost the original frame order")
	}
}

func TestBenchmarkFrameCoverage(t *testing.T) {
	dir := t.TempDir()
	write := func(name, data string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("inventory.json", `{
		"schemaVersion":1, "run":"demo", "board":"blue", "capturedAt":"2026-01-01T00:00:00Z",
		"source":"simulated", "simulated":true, "imageSHA256":"`+strings.Repeat("a", 64)+`",
		"release":"1", "profile":"safe", "bios":"P3.00", "kernel":"6.18", "mesa":"26", "linuxFirmware":"20261224"
	}`)
	input := write("replay.json", `{
		"hardware":"fixture", "game":"Demo", "gameBuild":"1", "steamBranch":"stable", "steamBuild":"2",
		"renderer":"dxvk", "proton":"10", "route":"bridge", "durationSeconds":0.08,
		"resolution":"1920x1080", "refreshHz":60, "preset":"medium", "scaling":"100%", "frameCap":"off", "sync":"off",
		"cooling":"fan", "ambientC":21, "powerLimitW":120, "meter":"fixture", "frameSource":"export",
		"clockMethod":"mean", "temperatureMethod":"peak", "powerMethod":"meter"
	}`)
	const full = "10 10 20 40"
	for _, tc := range []struct{ name, samples, baseline, want string }{
		{"full", full, "", "not compared"},
		{"rounded", "10 10 20 39.5", "full", "matched"},
		{"lower-limit", strings.Repeat("3.96 ", 20), "full", "matched"},
		{"upper-limit", strings.Repeat("4.04 ", 20), "full", "matched"},
		{"below-limit", "79.199999", "full", "unsuitable"},
		{"above-limit", "80.800001", "full", "unsuitable"},
		{"short", "10", "", "unsuitable"},
		{"truncated", "10", "full", "unsuitable"},
		{"short-baseline", full, "short", "unsuitable"},
		{"long", full + " 20", "", "unsuitable"},
		{"long-baseline", full, "long", "unsuitable"},
	} {
		out := filepath.Join(dir, tc.name+".json")
		args := []string{"benchmark", "-run", dir, "-input", input, "-frames", write("frames.ms", tc.samples), "-out", out}
		if tc.baseline != "" {
			args = append(args, "-baseline", filepath.Join(dir, tc.baseline+".json"))
		}
		if err := run(args); err != nil {
			t.Fatal(err)
		}
		var result benchmarkResult
		if err := readBenchmarkJSON(out, &result); err != nil {
			t.Fatal(err)
		}
		if result.Comparison != tc.want || len(result.FrameMS) != len(strings.Fields(tc.samples)) || result.Stats == nil {
			t.Errorf("%s: got %s with frames %v and stats %+v, want %s with measurements", tc.name, result.Comparison, result.FrameMS, result.Stats, tc.want)
		}
	}
}
