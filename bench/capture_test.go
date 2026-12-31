package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCapturePreservesRedactions(t *testing.T) {
	input, out := t.TempDir(), t.TempDir()
	for file, data := range map[string]string{
		"status.json": `{"release":"2","profile":"balanced","qualification":{},"job":{"result":"player@example.org"},"cooling":{"board":"S4EWNX0R123456"}}`,
		"bc250.json":  `{"kernel":"6.18.71","serial":"S4EWNX0R123456"}`,
		"diagnostics.txt": `== status
{"release":"2","profile":"[redacted]","job":{"result":"[redacted]"},"cooling":{"board":"[redacted]"}}
== bios_version
P3.00
== warnings
player@example.org S4EWNX0R123456`,
	} {
		if err := os.WriteFile(filepath.Join(input, file), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"capture", "-source", "recorded", "-board", "blue", "-input", input, "-out", out, "-run"}
	if err := run(append(args, "cold-01")); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(out, "cold-01")
	files, err := os.ReadDir(dir)
	if err != nil || len(files) == 0 {
		t.Fatalf("missing evidence: %v", err)
	}
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(dir, file.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for _, private := range []string{"player@example.org", "S4EWNX0R123456", "balanced"} {
			if bytes.Contains(data, []byte(private)) {
				t.Errorf("%s restored %q", file.Name(), private)
			}
		}
	}
	const hidden = `== [redacted]
{"release":"2","profile":"balanced"}`
	if err := os.WriteFile(filepath.Join(input, "diagnostics.txt"), []byte(hidden), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(append(args, "cold-02")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(out, "cold-02", "inventory.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	for field, want := range map[string]any{"release": nil, "profile": nil, "source": "recorded", "simulated": true} {
		if got, ok := fields[field]; !ok || got != want {
			t.Errorf("recorded VM with no status heading: got %s=%v, want %v", field, got, want)
		}
	}
}
