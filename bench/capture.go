package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type inventory struct {
	SchemaVersion int         `json:"schemaVersion"`
	Run           string      `json:"run"`
	Board         string      `json:"board"`
	Source        string      `json:"source"`
	Simulated     *bool       `json:"simulated"`
	CapturedAt    time.Time   `json:"capturedAt"`
	ImageSHA256   *string     `json:"imageSHA256"`
	Release       *string     `json:"release"`
	Profile       *string     `json:"profile"`
	BIOS          *string     `json:"bios"`
	Kernel        *string     `json:"kernel"`
	Mesa          *string     `json:"mesa"`
	LinuxFirmware *string     `json:"linuxFirmware"`
	Diagnostics   diagnostics `json:"diagnostics"`
	Review        string      `json:"review"`
}

type diagnostics struct {
	BIOSDate    *string `json:"biosDate"`
	Kernel      *string `json:"kernel"`
	FailedUnits *int    `json:"failedUnits"`
}

func capture(args []string) error {
	record := inventory{SchemaVersion: 1, Review: "Review manually before sharing."}
	flags := flag.NewFlagSet("gabe-bench capture", flag.ContinueOnError)
	flags.StringVar(&record.Run, "run", "", "new run name")
	flags.StringVar(&record.Board, "board", "", "private board alias, not a serial number")
	flags.StringVar(&record.Source, "source", "", "simulated, recorded or physical")
	out := flags.String("out", "", "existing private directory for runs")
	input := flags.String("input", "", "directory with saved inputs instead of the console")
	digest := flags.String("sha256", "", "verified image SHA-256, if known")
	if err := flags.Parse(args); err != nil {
		return err
	}
	name := regexp.MustCompile(`^[a-z][a-z0-9-]{0,15}$`)
	if flags.NArg() != 0 || *out == "" || !name.MatchString(record.Run) || !name.MatchString(record.Board) {
		return errors.New("supply -out, -run and -board. Use a lower-case letter then up to 15 lower-case letters, digits or hyphens for names")
	}
	switch record.Source {
	case "simulated":
	case "physical":
		if *input != "" {
			return errors.New("physical capture cannot use saved inputs")
		}
	case "recorded":
		if *input == "" {
			return errors.New("recorded capture requires -input")
		}
	default:
		return errors.New("set -source to simulated, recorded or physical")
	}
	if *digest != "" {
		record.ImageSHA256 = checked(strings.ToLower(*digest), `[0-9a-f]{64}`)
		if record.ImageSHA256 == nil {
			return errors.New("use 64 hexadecimal digits for -sha256")
		}
	}
	record.CapturedAt = time.Now().UTC()
	if err := record.collect(*input); err != nil {
		return err
	}
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(*out, ".capture-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := os.WriteFile(filepath.Join(tmp, "inventory.json"), append(data, '\n'), 0o600); err != nil {
		return err
	}
	// Publish the complete run together. Rename refuses an existing directory.
	dest := filepath.Join(*out, record.Run)
	if err := os.Rename(tmp, dest); err != nil {
		return err
	}
	fmt.Println(dest, record.Review)
	return nil
}

func checked(value, pattern string) *string {
	if !regexp.MustCompile("^" + pattern + "$").MatchString(value) {
		return nil
	}
	return &value
}

func (record *inventory) collect(input string) error {
	boardPath := "/etc/gabe-station/bc250.json"
	read := func(file string, args ...string) ([]byte, error) {
		if input != "" {
			return os.ReadFile(filepath.Join(input, file))
		}
		return exec.CommandContext(context.Background(), "gabectl", args...).Output()
	}
	if input != "" {
		boardPath = filepath.Join(input, "bc250.json")
	}
	versions, err := os.ReadFile(boardPath)
	if err != nil && (!errors.Is(err, os.ErrNotExist) || record.Source == "physical") {
		return err
	}
	var board struct {
		Kernel, Mesa string
		Firmware     string `json:"linux-firmware"`
	}
	if err == nil && json.Unmarshal(versions, &board) != nil {
		return errors.New("invalid bc250.json")
	}
	const version = `[0-9]{1,4}(?:\.[0-9]{1,4}){0,2}`
	record.Kernel = checked(board.Kernel, version)
	record.Mesa = checked(board.Mesa, version)
	record.LinuxFirmware = checked(board.Firmware, `20[0-9]{6}`)

	raw, err := read("status.json", "status", "--json")
	if err != nil {
		return fmt.Errorf("read status: %w", err)
	}
	type status struct {
		Release, Profile string
		Qualification    *struct{}
		Simulated        *bool
	}
	var current status
	if json.Unmarshal(raw, &current) != nil {
		return errors.New("invalid status JSON")
	}
	report, err := read("diagnostics.txt", "diagnostics")
	if err != nil {
		return fmt.Errorf("read diagnostics: %w", err)
	}
	// The service writes status first. A heading in a log is not a status report.
	var redacted status
	body, ok := strings.CutPrefix(string(report), "== status\n")
	body, _, _ = strings.Cut(body, "\n== ")
	if ok && json.Unmarshal([]byte(body), &redacted) == nil {
		if redacted.Release == current.Release {
			record.Release = checked(current.Release, version)
		}
		if redacted.Profile == current.Profile {
			record.Profile = checked(current.Profile, `(?:safe|balanced|performance)`)
		}
	}
	simulated := record.Source == "simulated" || current.Qualification != nil || redacted.Qualification != nil ||
		(current.Simulated != nil && *current.Simulated) || (redacted.Simulated != nil && *redacted.Simulated)
	if simulated && record.Source == "physical" {
		return errors.New("the VM cannot supply a physical capture")
	}
	if simulated || record.Source == "physical" || current.Simulated != nil || redacted.Simulated != nil {
		record.Simulated = &simulated
	}
	for section := range strings.SplitSeq("\n"+string(report), "\n== ") {
		title, body, _ := strings.Cut(section, "\n")
		body = strings.TrimSpace(body)
		switch title {
		case "bios_version":
			record.BIOS = checked(body, `[A-Z]?[0-9]{1,3}\.[0-9]{1,3}`)
		case "bios_date":
			record.Diagnostics.BIOSDate = checked(body, `[0-9]{2}/[0-9]{2}/[0-9]{4}`)
		case "kernel":
			record.Diagnostics.Kernel = checked(body, version+`(?:-nixos)?`)
		case "failed units":
			if body == "" {
				record.Diagnostics.FailedUnits = new(int)
			} else if !strings.Contains(body, "systemctl:") {
				record.Diagnostics.FailedUnits = new(strings.Count(body, "\n") + 1)
			}
		}
	}
	return nil
}
