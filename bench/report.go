package main

import (
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"os"
	"reflect"
	"slices"
	"time"
)

//go:embed report.html
var reportHTML string

type reportRun struct {
	runLog
	Number                int
	Source, Outcome, Next string
	Physical              string
}

func (r reportRun) Observed(event string) bool {
	return slices.ContainsFunc(r.Events, func(o observation) bool { return o.Event == event })
}

type reportSample struct {
	benchmarkResult
	Number int
	Run    *reportRun
}

func (s reportSample) Eligible() bool { return s.complete() }

// A copied inventory need not have come from capture. Only display its
// alias, run name and recognised configuration values, never arbitrary text.
func describeRun(log runLog, number int) (reportRun, error) {
	c := log.Capture
	const alias = `[a-z][a-z0-9-]{0,15}`
	const version = `[0-9]{1,4}(?:\.[0-9]{1,4}){0,2}`
	if checked(c.Board, alias) == nil || checked(c.Run, alias) == nil ||
		checked(c.Source, `(?:simulated|recorded|physical)`) == nil {
		return reportRun{}, errors.New("invalid board alias, run name or source")
	}
	for field, pattern := range map[*string]string{
		c.Release: version, c.Kernel: version, c.Mesa: version, c.LinuxFirmware: `20[0-9]{6}`,
		c.BIOS: `[A-Z]?[0-9]{1,3}\.[0-9]{1,3}`, c.Profile: `(?:safe|balanced|performance)`,
		c.ImageSHA256: `[0-9a-f]{64}`, c.Diagnostics.Kernel: version + `(?:-nixos)?`,
	} {
		if field != nil && checked(*field, pattern) == nil {
			return reportRun{}, errors.New("invalid inventory configuration")
		}
	}
	r := reportRun{runLog: log, Number: number, Source: c.Source, Outcome: "INCOMPLETE", Physical: "NOT RUN"}
	if c.Source != "simulated" {
		switch {
		case c.Simulated == nil:
			r.Source += " (simulation unknown)"
		case *c.Simulated:
			r.Source += " (simulated)"
		case c.Source == "physical" && c.ImageSHA256 != nil && c.Release != nil && len(log.Events) > 0:
			r.Physical = "manual review required"
			if log.FirstFailure != nil {
				r.Physical = "FAIL"
			}
		}
	}
	switch {
	case log.FirstFailure != nil:
		r.Outcome, r.Next = "FAIL", "Stop. Keep the first failure and start a new series for a retry."
	case log.ColdBoots < 50:
		r.Next = "Time the next cold boot to usable Gaming Mode and check the save."
	case log.RoundTrips < 20:
		r.Next = "Open Control Centre and return to usable Gaming Mode."
	case log.Load < 8*time.Hour:
		r.Next = "Record one continuous eight-hour mixed load and check the save."
	case c.ImageSHA256 == nil || c.Release == nil:
		r.Next = "Verify the image and release before starting a new series."
	default:
		r.Outcome, r.Next = "Targets met", "Review the evidence against the physical checklist."
		if c.Source == "simulated" {
			r.Outcome, r.Next = "PASS", "Keep this rehearsal separate from board tests."
		}
	}
	return r, nil
}

func report(args []string) error {
	var dirs, paths []string
	flags := flag.NewFlagSet("gabe-bench report", flag.ContinueOnError)
	out := flags.String("out", "", "new HTML file on durable private storage")
	flags.Func("run", "capture directory (repeat for each run)", func(dir string) error {
		dirs = append(dirs, dir)
		return nil
	})
	flags.Func("result", "optional benchmark JSON (repeat for each result)", func(path string) error {
		paths = append(paths, path)
		return nil
	})
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *out == "" || len(dirs) == 0 || slices.Contains(dirs, "") {
		return errors.New("supply -out and at least one -run")
	}
	var page struct {
		Runs   []reportRun
		Groups [][]reportSample
	}
	for i, dir := range dirs {
		log, err := readLog(dir)
		if err != nil {
			return err
		}
		r, err := describeRun(log, i+1)
		if err != nil {
			return err
		}
		page.Runs = append(page.Runs, r)
	}
	for i, path := range paths {
		var b benchmarkResult
		if err := readBenchmarkJSON(path, &b); err != nil {
			return err
		}
		matches := func(r reportRun) bool { return reflect.DeepEqual(b.Capture, r.Capture) }
		run := slices.IndexFunc(page.Runs, matches)
		if run < 0 {
			return fmt.Errorf("result %d does not match a supplied capture", i+1)
		}
		if slices.ContainsFunc(page.Runs[run+1:], matches) {
			return fmt.Errorf("result %d matches multiple supplied captures", i+1)
		}
		if checked(b.Replay.Renderer, `(?:vulkan|dxvk|vkd3d-proton)`) == nil {
			return fmt.Errorf("result %d has an invalid renderer", i+1)
		}
		// Missing fields in a partial stats object decode as zero. A real
		// export has positive frame times and rates, or no statistics.
		if s := b.Stats; s != nil && (len(b.FrameMS) == 0 || s.AverageFPS <= 0 || s.Low1FPS <= 0 ||
			s.MedianMS <= 0 || s.P95MS <= 0 || s.P99MS <= 0 || !known(s.Method)) {
			b.Stats = nil
		}
		// A stored comparison describes an earlier choice of baseline, not
		// necessarily any replay supplied to this report.
		group := slices.IndexFunc(page.Groups, func(g []reportSample) bool {
			return b.comparableTo(g[0].benchmarkResult)
		})
		sample := reportSample{b, i + 1, &page.Runs[run]}
		if group < 0 {
			page.Groups = append(page.Groups, []reportSample{sample})
		} else {
			page.Groups[group] = append(page.Groups[group], sample)
		}
	}
	t, err := template.New("report").Parse(reportHTML)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(*out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	return errors.Join(t.Execute(file, page), file.Sync(), file.Close())
}
