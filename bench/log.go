package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"time"
)

type observation struct {
	Capture    inventory     `json:"capture"`
	ObservedAt time.Time     `json:"observedAt"`
	Event      string        `json:"event"`
	Duration   time.Duration `json:"durationNS,omitempty"`
	Result     string        `json:"result"`
	Save       string        `json:"save,omitempty"`
}

type runLog struct {
	Capture               inventory
	Events                []observation
	ColdBoots, RoundTrips int
	Load                  time.Duration
	FirstFailure          *observation
}

func (log *runLog) observe(o observation) error {
	if !reflect.DeepEqual(o.Capture, log.Capture) || o.ObservedAt.IsZero() {
		return errors.New("observation does not match the capture or lacks a timestamp")
	}
	switch o.Event {
	case "cold-boot", "restart", "round-trip", "mixed-load":
	default:
		return errors.New("set -event to cold-boot, restart, round-trip or mixed-load")
	}
	if o.Duration < 0 || (o.Save != "" && o.Save != "intact" && o.Save != "damaged") {
		return errors.New("invalid duration or save observation")
	}
	failed := o.Save == "damaged"
	switch o.Result {
	case "failed", "hang", "gpu-reset", "storage-error", "interrupted":
		failed = true
	case "returned", "complete":
		if (o.Event == "mixed-load") != (o.Result == "complete") {
			return errors.New("use -result complete for mixed load and returned for Gaming Mode")
		}
		if o.Event != "round-trip" && (o.Duration == 0 || o.Save == "") {
			return errors.New("supply the observed -duration and -save intact or damaged")
		}
	default:
		return errors.New("supply an observed -result (see log -h)")
	}
	log.Events = append(log.Events, o)
	if failed {
		if log.FirstFailure == nil {
			log.FirstFailure = &o
		}
		log.ColdBoots, log.RoundTrips, log.Load = 0, 0, 0
		return nil
	}
	switch o.Event {
	case "cold-boot":
		log.ColdBoots++
	case "restart":
		log.ColdBoots = 0
	case "round-trip":
		log.RoundTrips++
	case "mixed-load":
		// Each observation covers one continuous interval, never a delta.
		log.Load = o.Duration
	}
	return nil
}

func readLog(dir string) (runLog, error) {
	var log runLog
	data, err := os.ReadFile(filepath.Join(dir, "inventory.json"))
	if err != nil {
		return log, err
	}
	c := &log.Capture
	if json.Unmarshal(data, c) != nil || c.SchemaVersion != 1 || c.Run == "" || c.Board == "" || c.Source == "" || c.CapturedAt.IsZero() {
		return log, errors.New("invalid run inventory")
	}
	data, err = os.ReadFile(filepath.Join(dir, "observations.jsonl"))
	if errors.Is(err, os.ErrNotExist) {
		return log, nil
	}
	if err != nil {
		return log, err
	}
	for len(data) != 0 {
		line, rest, ok := bytes.Cut(data, []byte{'\n'})
		var o observation
		if !ok || json.Unmarshal(line, &o) != nil {
			return log, errors.New("incomplete or invalid observation log")
		}
		if err := log.observe(o); err != nil {
			return log, err
		}
		data = rest
	}
	return log, nil
}

func logRun(args []string) error {
	var o observation
	flags := flag.NewFlagSet("gabe-bench log", flag.ContinueOnError)
	dir := flags.String("run", "", "capture directory (alone to show progress)")
	flags.StringVar(&o.Event, "event", "", "cold-boot, restart, round-trip or mixed-load")
	flags.DurationVar(&o.Duration, "duration", 0, "measured boot time or single continuous load interval, e.g. 32s or 8h")
	flags.StringVar(&o.Result, "result", "", "returned, complete, failed, hang, gpu-reset, storage-error or interrupted")
	flags.StringVar(&o.Save, "save", "", "intact or damaged")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *dir == "" {
		return errors.New("supply -run with a capture directory")
	}
	log, err := readLog(*dir)
	if err != nil {
		return err
	}
	c := log.Capture
	if flags.NFlag() > 1 {
		o.Capture, o.ObservedAt = c, time.Now().UTC()
		if err := log.observe(o); err != nil {
			return err
		}
		file, err := os.OpenFile(filepath.Join(*dir, "observations.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return err
		}
		if err := errors.Join(json.NewEncoder(file).Encode(o), file.Sync(), file.Close()); err != nil {
			return err
		}
	}
	fmt.Printf("%s %s %s: cold boots %d/50, round trips %d/20, continuous load %s/8h\n", c.Source, c.Board, c.Run, log.ColdBoots, log.RoundTrips, log.Load)
	if f := log.FirstFailure; f != nil {
		fmt.Printf("First failure: %s %s %s", f.ObservedAt.Format(time.RFC3339Nano), f.Event, f.Result)
		if f.Save != "" {
			fmt.Printf(", save %s", f.Save)
		}
		fmt.Println()
	}
	if c.Source != "physical" || c.Simulated == nil || *c.Simulated || c.ImageSHA256 == nil || c.Release == nil {
		fmt.Println("Physical acceptance: NOT RUN")
	}
	return nil
}
