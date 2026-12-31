package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func recordedRun(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	const status = `{"release":"1","profile":"safe"}`
	for file, body := range map[string]string{"status.json": status, "diagnostics.txt": "== status\n" + status} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := run([]string{
		"capture", "-source", "recorded", "-input", dir, "-out", dir,
		"-run", "cold", "-board", "blue", "-sha256", strings.Repeat("a", 64),
	}); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "cold")
}

func TestFailedBootBreaksStreak(t *testing.T) {
	dir := recordedRun(t)
	record := func(event string) {
		t.Helper()
		if err := run(append([]string{"log", "-run", dir, "-event"}, strings.Fields(event)...)); err != nil {
			t.Fatal(err)
		}
	}
	const cold = "cold-boot -duration 21s -result returned -save intact"
	for range 49 {
		record(cold)
	}
	record("cold-boot -result hang")
	record(cold)
	log, err := readLog(dir)
	if err != nil || log.ColdBoots != 1 || len(log.Events) != 51 || log.Events[0].Duration != 21*time.Second {
		t.Fatalf("after failed boot: %d cold boots, %d events, %v", log.ColdBoots, len(log.Events), err)
	}
	record("cold-boot -duration 30s -result returned -save damaged")
	record(cold)
	record("restart -duration 18s -result returned -save intact")
	for range 20 {
		record("round-trip -result returned")
	}
	log, err = readLog(dir)
	if err != nil || log.ColdBoots != 0 || log.RoundTrips != 20 || log.FirstFailure == nil || log.FirstFailure.Result != "hang" {
		t.Fatalf("after restart: %d cold boots, %d trips, first failure %v, %v", log.ColdBoots, log.RoundTrips, log.FirstFailure, err)
	}
}

func TestLogRejectsAnotherCapture(t *testing.T) {
	dir := recordedRun(t)
	args := []string{"log", "-run", dir, "-event", "round-trip", "-result", "returned"}
	if err := run(args); err != nil {
		t.Fatal(err)
	}
	log, err := readLog(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*inventory){
		func(c *inventory) { c.Board = "red" },
		func(c *inventory) { c.ImageSHA256 = new(strings.Repeat("b", 64)) },
		func(c *inventory) { c.Release = new("2") },
		func(c *inventory) { c.Run = "other" },
		func(c *inventory) { c.Source = "simulated" },
		func(c *inventory) { c.CapturedAt = c.CapturedAt.Add(time.Second) },
	} {
		c := log.Capture
		change(&c)
		data, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "inventory.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
		if run(args) == nil {
			t.Fatalf("accepted events from another capture: %s", data)
		}
	}
}

func TestInterruptedLoadDoesNotAccumulate(t *testing.T) {
	dir := recordedRun(t)
	for _, result := range []string{"complete", "interrupted", "complete"} {
		if err := run([]string{"log", "-run", dir, "-event", "mixed-load", "-duration", "4h", "-result", result, "-save", "intact"}); err != nil {
			t.Fatal(err)
		}
	}
	log, err := readLog(dir)
	if err != nil || log.Load != 4*time.Hour || log.FirstFailure == nil || log.FirstFailure.Result != "interrupted" {
		t.Fatalf("load %s, first failure %v, %v", log.Load, log.FirstFailure, err)
	}
}
