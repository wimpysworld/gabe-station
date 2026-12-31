//go:build gallery

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/guigui-gui/guigui"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"golang.org/x/image/font/gofont/gomono"

	"github.com/wimpysworld/gabe-station/internal/control"
	"github.com/wimpysworld/gabe-station/internal/station"
)

type galleryClient struct {
	status    station.Status
	statusErr error
	callErr   error
}

func (c galleryClient) Status() (station.Status, error) { return c.status, c.statusErr }

func (c galleryClient) Call(method string, _ ...string) (string, error) {
	if c.callErr != nil || method != "Diagnostics" {
		return "", c.callErr
	}
	data, err := json.MarshalIndent(c.status, "", "  ")
	return fmt.Sprintf("== status\n%s\n== next step\n%s\n", data, c.status.Summary().Advice), err
}

type galleryScene struct {
	Title, Slug string
	model       *control.Model
	scroll      int
}

func galleryScenes() []galleryScene {
	base := station.Status{
		Release: "2", Next: "2", Previous: "1", Update: "available 3", Profile: "safe",
		Simulated:    true,
		Storage:      &station.Storage{TotalBytes: 455 << 30, AvailableBytes: 749 << 27},
		FailedUnits:  new(uint32),
		ReleaseNotes: "Simulated: Fixes a problem when reading game storage on startup.\nThe console now shows more details when a network service fails.",
		UpdateNotes:  "Simulated: Games now resume faster after a full system shutdown.\nChecks for a new release at startup and when you return to play.",
		Profiles:     map[string]string{"safe": "Factory settings", "balanced": "Simulated higher clock"},
		Tests: map[string]string{
			"load": "Simulated load", "memory-4": "Simulate 4096 MiB with 16 GiB of disk swap",
			"memory-512-dynamic": "Simulate 512 MiB dynamic with 16 GiB of disk swap",
			"memory-6":           "Simulate 6144 MiB with 16 GiB of disk swap",
			"memory-8":           "Simulate 8192 MiB with 16 GiB of disk swap",
		},
		Qualification: &station.Qualification{Phase: "idle", Candidate: "safe", LastPass: "safe"},
		CPU:           &station.CPU{Active: 6},
		Cooling: &station.Cooling{
			Board: "BC-250", Firmware: "P3.00", Modified: new(false), FrequencyFix: "image", IdleFix: "image",
			Governor: "factory", FanOwner: "firmware", FanRPM: new(1800), CPUC: new(50), GPUC: new(56),
			CPUMHz: new(3200), GPUMHz: new(1500), Utilisation: new(40), PowerW: new(90), Throttled: new(false),
		},
		Graphics: &station.Graphics{
			Active: 24, Qualified: 24, Recommended: 24, Maximum: 40,
			Safe:        station.GraphicsProfile{CUs: 24},
			Balanced:    station.GraphicsProfile{Reason: "not qualified"},
			Performance: station.GraphicsProfile{Reason: "not qualified"},
		},
	}
	var scenes []galleryScene
	client := galleryClient{status: base}
	add := func(page control.Page, label string, buttons ...control.Button) *control.Model {
		m := control.New(client)
		m.Page = page
		poll := func() {
			now := time.Now()
			m.Update(now)
			synctest.Wait()
			m.Update(now)
		}
		poll()
		for _, button := range buttons {
			m.Input(button)
		}
		if m.Busy && (page == control.Diagnostics || client.callErr != nil) {
			poll()
		}
		title := page.String() + " / " + label
		slug := strings.ToLower(strings.ReplaceAll(page.String()+" "+label, " ", "-"))
		scenes = append(scenes, galleryScene{Title: title, Slug: slug, model: m})
		return m
	}
	const open, down, confirm = control.Select, control.Down, control.Select
	add(control.Overview, "Menu")
	add(control.Overview, "Keyboard", open).SetConnected(false)
	client.statusErr = errors.New("Console service unavailable")
	add(control.Overview, "Service disconnected")
	client.statusErr = nil
	client.status = station.Status{Release: "2", Profile: "safe", Simulated: true}
	add(control.Overview, "Missing releases")
	client.status = base
	client.status.Storage, client.status.FailedUnits = nil, nil
	add(control.Overview, "Readings unavailable")
	add(control.Diagnostics, "Readings unavailable")
	client.status = base
	client.status.Storage = &station.Storage{TotalBytes: base.Storage.TotalBytes}
	add(control.Overview, "Full storage")
	add(control.Diagnostics, "Full storage")
	client.status = base
	client.status.FailedUnits = new(uint32(2))
	add(control.Overview, "Failed units")
	add(control.Diagnostics, "Failed units")
	client.status = base
	client.status.Trial, client.status.Update, client.status.UpdateNotes = true, "unconfirmed 2", ""
	add(control.Overview, "Trial")
	add(control.Diagnostics, "Trial")
	staged := base
	staged.Next, staged.Previous, staged.Update = "3", "2", "staged 3"
	staged.Job = &station.Job{Operation: "stage", State: station.Done, Result: staged.Update}
	client.status = staged
	add(control.Overview, "Staged")

	client.status = base
	add(control.Updates, "Menu")
	add(control.Updates, "Check", open)
	add(control.Updates, "Waiting", open, confirm)
	add(control.Updates, "Stage confirmation", open, down, confirm)
	client.status.ReleaseNotes, client.status.UpdateNotes = "", ""
	add(control.Updates, "Notes unavailable", open, down)
	client.status = base
	client.callErr = errors.New("you are not authorised to do this")
	add(control.Updates, "Request failed", open, confirm)
	add(control.Diagnostics, "Report denied", open)
	client.callErr = nil
	client.status.Update, client.status.UpdateNotes = "downloading 3", ""
	client.status.Job = &station.Job{Operation: "stage", State: station.Running, Progress: -1}
	add(control.Updates, "Unknown progress", open, down)
	client.status.Job = &station.Job{Operation: "stage", State: station.Running, Progress: 60}
	add(control.Updates, "Staging progress", open, down)
	add(control.Updates, "Controller disconnected", open, down).SetConnected(false)
	client.status.Previous, client.status.Update = "", "failed 3"
	client.status.Job = &station.Job{Operation: "stage", State: station.Failed, Result: client.status.Update}
	add(control.Updates, "Staging failed", open, down)
	client.status = staged
	add(control.Updates, "Staged notes", open, down, down)
	add(control.Updates, "Restart confirmation", open, down, down, confirm, control.Right)

	client.status = base
	add(control.Recovery, "Menu")
	add(control.Recovery, "Rollback confirmation", open, confirm, control.Right).SetConnected(false)
	client.status.Next, client.status.Previous, client.status.Update = "1", "", "rejected 2"
	client.status.UpdateNotes = ""
	client.status.Job = &station.Job{Operation: "rollback", State: station.Done, Result: client.status.Update}
	add(control.Recovery, "Rollback scheduled", open)
	client.status = base
	client.status.Previous = ""
	add(control.Recovery, "No previous release", open)

	client.status = base
	add(control.Hardware, "Menu")
	add(control.Hardware, "Apply profile", open, confirm)
	add(control.Hardware, "Qualify profile", open, down, down, confirm)
	add(control.Hardware, "Restart and test", open, down, down, confirm, control.Right)
	add(control.Hardware, "Scrolled tests", open, down, down, down, down, down, down, down)
	add(control.Hardware, "Run test", open, down, down, down, confirm)
	client.status.Trial = true
	add(control.Hardware, "Trial lock", open)
	client.status = station.Status{Profile: "safe"}
	add(control.Hardware, "No profiles")
	for _, phase := range []string{"pending", "running", "applying", "selected"} {
		client.status = base
		client.status.Qualification = &station.Qualification{Phase: phase, Candidate: "balanced", LastPass: "safe"}
		if phase == "running" {
			client.status.CPU = &station.CPU{Active: 8}
			client.status.Qualification.Attempts = 1
		}
		client.status.Profile = client.status.Qualification.Profile()
		add(control.Hardware, "Qualification "+phase, open, down, down)
	}
	failed := base
	failed.CPU = &station.CPU{Active: 8, PowerOffRequired: true}
	failed.Qualification = &station.Qualification{Phase: "failed", Candidate: "safe", LastPass: "safe", Attempts: 1, Reason: "CPU and memory failed"}
	client.status = failed
	add(control.Hardware, "Qualification failed", open, down, down)
	hot := *base.Cooling
	hot.Throttled, hot.Reason = new(true), "thermal throttling"
	client.status = base
	client.status.Cooling = &hot
	add(control.Hardware, "Tuning blocked", open)

	client.status = base
	add(control.Diagnostics, "Menu")
	add(control.Diagnostics, "Report", open)
	add(control.Diagnostics, "Scrolled report", open).SetConnected(false)
	scenes[len(scenes)-1].scroll = 4

	add(control.Cooling, "Menu")
	client.status.Cooling = &station.Cooling{Governor: "factory", Reason: "sensors missing"}
	client.status.CPU, client.status.Graphics = &station.CPU{}, nil
	add(control.Cooling, "Missing sensors", open)
	client.status = base
	client.status.Cooling = &hot
	add(control.Cooling, "Throttling", open)

	client.status = base
	add(control.Graphics, "Menu")
	client.status.CPU = &station.CPU{Active: 8, Qualified: true}
	client.status.Profile = "balanced"
	client.status.Qualification = &station.Qualification{Phase: "passed", Candidate: "balanced", LastPass: "balanced", Attempts: 1}
	results := station.Graphics{
		Active: 38, Qualified: 40, Recommended: 38, Maximum: 40,
		Safe: station.GraphicsProfile{CUs: 24, FrameUS: 16000}, Balanced: station.GraphicsProfile{CUs: 38, FrameUS: 14000},
		Performance: station.GraphicsProfile{CUs: 40, FrameUS: 15000},
	}
	client.status.Graphics = &results
	add(control.Graphics, "Qualification passed", open)
	excluded := results
	excluded.Qualified = 38
	excluded.Excluded = []station.PairExclusion{{Group: 3, Bit: 4, Reason: "GPU reset"}}
	excluded.Performance = station.GraphicsProfile{Reason: "unavailable mask"}
	client.status.Graphics = &excluded
	add(control.Graphics, "Excluded pair", open)
	client.status = failed
	add(control.Graphics, "Power off required", open)
	return scenes
}

// Keep the real widget tree and drawing code, but do not poll live input or the service.
type galleryRoot struct{ centre }

func (r *galleryRoot) Tick(*guigui.Context, *guigui.WidgetBounds) error {
	guigui.RequestRedraw(r)
	return nil
}

var gallerySizes = []image.Point{{X: 1280, Y: 720}, {X: 1920, Y: 1080}, {X: 3840, Y: 2160}}

type galleryGame struct {
	ebiten.Game
	root   *galleryRoot
	scenes []galleryScene
	dir    string
}

func (g *galleryGame) Layout(w, h int) (int, int) { return w, h }

func (g *galleryGame) Update() error {
	for _, size := range gallerySizes {
		g.Game.(ebiten.LayoutFer).LayoutF(float64(size.X), float64(size.Y))
		screen := ebiten.NewImage(size.X, size.Y)
		frame := image.NewRGBA(screen.Bounds())
		for _, scene := range g.scenes {
			g.root.model, g.root.lines, g.root.scroll = scene.model, reportLines(scene.model.Report), scene.scroll
			if err := g.Game.Update(); err != nil {
				return err
			}
			g.Draw(screen)
			screen.ReadPixels(frame.Pix)
			var buf bytes.Buffer
			if err := png.Encode(&buf, frame); err != nil {
				return err
			}
			name := fmt.Sprintf("%s-%dx%d.png", scene.Slug, size.X, size.Y)
			if err := os.WriteFile(filepath.Join(g.dir, name), buf.Bytes(), 0o644); err != nil {
				return err
			}
		}
		screen.Deallocate()
	}
	return ebiten.Termination
}

func TestControlGallery(t *testing.T) {
	name := os.Getenv("GABE_GALLERY")
	if !filepath.IsLocal(name) || filepath.Base(name) != name || name == "." {
		t.Fatal("specify a gallery name with just control-gallery NAME")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	g := galleryGame{root: &galleryRoot{}, dir: filepath.Join(home, "Volatile/gabe-station/control-centre", name)}
	if err := os.MkdirAll(g.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(*testing.T) { g.scenes = galleryScenes() })
	icon, err := png.Decode(bytes.NewReader(iconPNG))
	if err != nil {
		t.Fatal(err)
	}
	g.root.logo.SetImage(ebiten.NewImageFromImage(icon))
	g.root.mono, err = text.NewGoTextFaceSource(bytes.NewReader(gomono.TTF))
	if err != nil {
		t.Fatal(err)
	}
	ebiten.SetWindowVisible(false)
	err = guigui.RunWithCustomFunc(g.root, nil, func(game ebiten.Game, opts *ebiten.RunGameOptions) error {
		g.Game = game
		return ebiten.RunGameWithOptions(&g, opts)
	})
	if err != nil {
		t.Fatal(err)
	}
	var index bytes.Buffer
	data := struct {
		Name   string
		Scenes []galleryScene
		Sizes  []image.Point
	}{name, g.scenes, gallerySizes}
	if err := template.Must(template.New("index").Parse(galleryHTML)).Execute(&index, data); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(g.dir, "index.html")
	if err := os.WriteFile(path, index.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Log(path)
}

const galleryHTML = `<!doctype html>
<html lang="en-GB"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Control Centre / {{.Name}}</title>
<style>
body{background:#100e23;color:#faf8ff;font:1rem/1.5 system-ui;margin:2vw}
h2{font-size:1.25rem;margin:2rem 0 .5rem}
section{display:grid;grid-template-columns:repeat(3,1fr);gap:1rem}
a{min-width:0;color:#38d6f5}a:focus-visible,a:hover{outline:3px solid #ffb938;outline-offset:3px}
img{display:block;width:100%;height:auto;margin-bottom:.4rem}
@media(max-width:900px){section{grid-template-columns:1fr}}
</style>
<h1>Control Centre / {{.Name}}</h1>
<p>Synthetic console data. Select a preview to open the original PNG.</p>
{{range $i, $scene := .Scenes}}
<h2>{{.Title}}</h2><section>
{{range $.Sizes}}{{$file := printf "%s-%dx%d.png" $scene.Slug .X .Y}}
<a href="{{$file}}"><img {{if gt $i 1}}loading="lazy" {{end}}src="{{$file}}" alt="{{$scene.Title}}" width="{{.X}}" height="{{.Y}}">{{.X}} × {{.Y}}</a>
{{end}}</section>
{{end}}</html>`
