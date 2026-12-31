package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

type conditions struct {
	Hardware          string   `json:"hardware"`
	Game              string   `json:"game"`
	GameBuild         string   `json:"gameBuild"`
	SteamBranch       string   `json:"steamBranch"`
	SteamBuild        string   `json:"steamBuild"`
	Renderer          string   `json:"renderer"`
	Proton            string   `json:"proton"`
	Route             string   `json:"route"`
	DurationSeconds   *float64 `json:"durationSeconds"`
	Resolution        string   `json:"resolution"`
	RefreshHz         *float64 `json:"refreshHz"`
	Preset            string   `json:"preset"`
	Scaling           string   `json:"scaling"`
	FrameCap          string   `json:"frameCap"`
	Sync              string   `json:"sync"`
	Cooling           string   `json:"cooling"`
	AmbientC          *float64 `json:"ambientC"`
	PowerLimitW       *float64 `json:"powerLimitW"`
	Meter             string   `json:"meter"`
	FrameSource       string   `json:"frameSource"`
	ClockMethod       string   `json:"clockMethod"`
	TemperatureMethod string   `json:"temperatureMethod"`
	PowerMethod       string   `json:"powerMethod"`
}

type replay struct {
	conditions
	SustainedCPUMHz *float64 `json:"sustainedCPUMHz"`
	SustainedGPUMHz *float64 `json:"sustainedGPUMHz"`
	PeakCPUC        *float64 `json:"peakCPUC"`
	PeakGPUC        *float64 `json:"peakGPUC"`
	MeanWallW       *float64 `json:"meanWallW"`
	PeakWallW       *float64 `json:"peakWallW"`
}

type frameStats struct {
	Method     string  `json:"method"`
	AverageFPS float64 `json:"averageFPS"`
	Low1FPS    float64 `json:"low1FPS"`
	MedianMS   float64 `json:"medianMS"`
	P95MS      float64 `json:"p95MS"`
	P99MS      float64 `json:"p99MS"`
}

type benchmarkResult struct {
	Capture    inventory   `json:"capture"`
	Replay     replay      `json:"replay"`
	FrameMS    []float64   `json:"frameMS"`
	Stats      *frameStats `json:"stats"`
	Baseline   string      `json:"baseline,omitempty"`
	Comparison string      `json:"comparison"`
}

func (b *benchmarkResult) importFrames(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	for i, field := range strings.Fields(string(data)) {
		ms, err := strconv.ParseFloat(field, 64)
		if err != nil || !(ms > 0) || math.IsInf(ms, 1) {
			return fmt.Errorf("frame %d: expected positive finite milliseconds", i+1)
		}
		b.FrameMS = append(b.FrameMS, ms)
	}
	n := len(b.FrameMS)
	if n == 0 {
		return errors.New("empty frame export")
	}
	sorted := slices.Clone(b.FrameMS)
	slices.Sort(sorted)
	fps := func(times []float64) float64 {
		var sum float64
		for _, ms := range times {
			sum += ms
		}
		return 1000 * float64(len(times)) / sum
	}
	rank := func(p int) float64 { return sorted[(p*n+99)/100-1] }
	b.Stats = &frameStats{
		Method:     "Nearest-rank frame times. FPS = 1000 / mean ms over all frames or the slowest ceil(N/100).",
		AverageFPS: fps(sorted),
		Low1FPS:    fps(sorted[n-(n+99)/100:]),
		MedianMS:   rank(50),
		P95MS:      rank(95),
		P99MS:      rank(99),
	}
	return nil
}

func known(value string) bool {
	value = strings.TrimSpace(value)
	return value != "" && !strings.EqualFold(value, "unknown")
}

func (b benchmarkResult) complete() bool {
	c, r := b.Capture, b.Replay
	if c.Run == "" || c.CapturedAt.IsZero() || c.Simulated == nil ||
		c.ImageSHA256 == nil || c.Release == nil || c.Profile == nil ||
		c.BIOS == nil || c.Kernel == nil || c.Mesa == nil || c.LinuxFirmware == nil ||
		r.DurationSeconds == nil || r.RefreshHz == nil || r.AmbientC == nil || r.PowerLimitW == nil ||
		b.Stats == nil || len(b.FrameMS) == 0 {
		return false
	}
	var totalNS float64
	for _, ms := range b.FrameMS {
		totalNS += ms * 1e6
	}
	totalNS = math.Round(totalNS)
	durationNS := *r.DurationSeconds * 1e9
	if totalNS < math.Round(0.99*durationNS) || totalNS > math.Round(1.01*durationNS) {
		return false
	}
	for _, s := range []string{
		c.Board, c.Source, *c.ImageSHA256, *c.Release, *c.Profile, *c.BIOS, *c.Kernel, *c.Mesa, *c.LinuxFirmware,
		r.Hardware, r.Game, r.GameBuild, r.SteamBranch, r.SteamBuild, r.Renderer, r.Proton, r.Route,
		r.Resolution, r.Preset, r.Scaling, r.FrameCap, r.Sync, r.Cooling, r.Meter, r.FrameSource,
		r.ClockMethod, r.TemperatureMethod, r.PowerMethod,
	} {
		if !known(s) {
			return false
		}
	}
	return r.Renderer == "vulkan" || !strings.EqualFold(strings.TrimSpace(r.Proton), "native")
}

func (b benchmarkResult) comparableTo(base benchmarkResult) bool {
	if !b.complete() || !base.complete() || !reflect.DeepEqual(b.Replay.conditions, base.Replay.conditions) {
		return false
	}
	// Separate captures can have the same configuration.
	c, ref := b.Capture, base.Capture
	c.Run, c.CapturedAt, c.Review = ref.Run, ref.CapturedAt, ref.Review
	c.Diagnostics.FailedUnits = ref.Diagnostics.FailedUnits
	return reflect.DeepEqual(c, ref) && b.Stats.Method == base.Stats.Method
}

func readBenchmarkJSON(path string, dst any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return errors.New("expected one JSON object")
	}
	return nil
}

func benchmark(args []string) error {
	flags := flag.NewFlagSet("gabe-bench benchmark", flag.ContinueOnError)
	dir := flags.String("run", "", "capture directory")
	input := flags.String("input", "", "replay settings and measurements (JSON)")
	frames := flags.String("frames", "", "whitespace-separated frame times in milliseconds, if available")
	baseline := flags.String("baseline", "", "earlier benchmark result to compare against")
	out := flags.String("out", "", "new private JSON result file")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *dir == "" || *input == "" || *out == "" {
		return errors.New("supply -run, -input and -out")
	}
	log, err := readLog(*dir)
	if err != nil {
		return err
	}
	b := benchmarkResult{Capture: log.Capture, Comparison: "unsuitable"}
	r := &b.Replay
	if err := readBenchmarkJSON(*input, r); err != nil {
		return err
	}
	switch r.Renderer {
	case "vulkan", "dxvk", "vkd3d-proton":
	default:
		return errors.New("set renderer to vulkan, dxvk or vkd3d-proton")
	}
	for _, value := range []*float64{r.DurationSeconds, r.RefreshHz, r.PowerLimitW, r.SustainedCPUMHz, r.SustainedGPUMHz, r.MeanWallW, r.PeakWallW} {
		if value != nil && *value <= 0 {
			return errors.New("duration, refresh, clocks and power must be positive or null")
		}
	}
	if (r.SustainedCPUMHz != nil || r.SustainedGPUMHz != nil) && !known(r.ClockMethod) ||
		(r.PeakCPUC != nil || r.PeakGPUC != nil) && !known(r.TemperatureMethod) ||
		(r.MeanWallW != nil || r.PeakWallW != nil) && !known(r.PowerMethod) ||
		*frames != "" && !known(r.FrameSource) {
		return errors.New("supply the source and method for each measurement")
	}
	if *frames != "" {
		if err := b.importFrames(*frames); err != nil {
			return err
		}
	}
	if *baseline != "" {
		var base benchmarkResult
		if err := readBenchmarkJSON(*baseline, &base); err != nil {
			return err
		}
		b.Baseline = filepath.Base(*baseline)
		if b.comparableTo(base) {
			b.Comparison = "matched"
		}
	} else if b.complete() {
		b.Comparison = "not compared"
	}
	file, err := os.OpenFile(*out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := errors.Join(json.NewEncoder(file).Encode(b), file.Sync(), file.Close()); err != nil {
		return err
	}
	fmt.Printf("%s %s %s: %s (%s)\n", b.Capture.Source, b.Capture.Board, b.Capture.Run, *out, b.Comparison)
	return nil
}
