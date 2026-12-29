// Command gabe-control runs the full-screen Control Centre.
package main

import (
	"bytes"
	_ "embed"
	"image"
	"image/png"
	"log"
	"strings"
	"time"

	"github.com/guigui-gui/guigui"
	"github.com/guigui-gui/guigui/basicwidget"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"golang.org/x/image/font/gofont/gomono"

	"github.com/wimpysworld/gabe-station/internal/control"
)

// Rasterised from pages/icon.svg at the size used on a 4K screen.
//
//go:embed icon.png
var iconPNG []byte

type centre struct {
	guigui.DefaultWidget
	model  *control.Model
	logo   basicwidget.Image
	mono   *text.GoTextFaceSource
	lines  []string
	scroll int

	pads []ebiten.GamepadID
	pad  ebiten.GamepadID
	held [len(bindings)]int
}

func main() {
	icon, err := png.Decode(bytes.NewReader(iconPNG))
	if err != nil {
		log.Fatal(err)
	}
	mono, err := text.NewGoTextFaceSource(bytes.NewReader(gomono.TTF))
	if err != nil {
		log.Fatal(err)
	}
	root := &centre{model: control.New(nil), mono: mono}
	root.logo.SetImage(ebiten.NewImageFromImage(icon))
	ebiten.SetFullscreen(true)
	ebiten.SetCursorMode(ebiten.CursorModeHidden)
	if err := guigui.Run(root, &guigui.RunOptions{Title: "Gabe Station Control Centre"}); err != nil {
		log.Fatal(err)
	}
}

func (c *centre) Build(_ *guigui.Context, adder *guigui.ChildAdder) error {
	adder.AddWidget(&c.logo)
	return nil
}

func (c *centre) Layout(_ *guigui.Context, bounds *guigui.WidgetBounds, layout *guigui.ChildLayouter) {
	b := bounds.Bounds()
	layout.LayoutWidget(&c.logo, control.Scale(b.Dx(), b.Dy(), image.Rect(48, 24, 112, 88)))
}

var bindings = [...]struct {
	key    ebiten.Key
	button ebiten.StandardGamepadButton
}{
	control.Up:     {ebiten.KeyArrowUp, ebiten.StandardGamepadButtonLeftTop},
	control.Down:   {ebiten.KeyArrowDown, ebiten.StandardGamepadButtonLeftBottom},
	control.Left:   {ebiten.KeyArrowLeft, ebiten.StandardGamepadButtonLeftLeft},
	control.Right:  {ebiten.KeyArrowRight, ebiten.StandardGamepadButtonLeftRight},
	control.Select: {ebiten.KeyEnter, ebiten.StandardGamepadButtonRightBottom},
	control.Back:   {ebiten.KeyEscape, ebiten.StandardGamepadButtonRightRight},
}

// Guigui gates HandleButtonInput on keyboard activity. Tick also runs when
// the controller is the only input device.
func (c *centre) Tick(_ *guigui.Context, _ *guigui.WidgetBounds) error {
	m := c.model
	report := m.Report
	if m.Update(time.Now()) {
		if m.Report != report {
			c.lines, c.scroll = reportLines(m.Report), 0
		}
		guigui.RequestRedraw(c)
	}
	pressed := c.readButton()
	if pressed < 0 {
		return nil
	}
	if m.Menu && pressed == control.Back {
		return ebiten.Termination
	}
	if m.Page == control.Diagnostics && !m.Menu {
		switch pressed {
		case control.Up:
			c.scroll = max(0, c.scroll-1)
		case control.Down:
			c.scroll = min(max(0, len(c.lines)-visibleLines), c.scroll+1)
		}
	}
	m.Input(pressed)
	guigui.RequestRedraw(c)
	return nil
}

func (c *centre) readButton() control.Button {
	m := c.model
	c.pads = ebiten.AppendGamepadIDs(c.pads[:0])
	var id ebiten.GamepadID
	var connected bool
	for _, candidate := range c.pads {
		if ebiten.IsStandardGamepadLayoutAvailable(candidate) {
			id, connected = candidate, true
			break
		}
	}
	changed := connected != m.Connected || id != c.pad
	if changed {
		m.SetConnected(connected)
		c.pad = id
		guigui.RequestRedraw(c)
	}
	var x, y float64
	if connected {
		x = ebiten.StandardGamepadAxisValue(id, ebiten.StandardGamepadAxisLeftStickHorizontal)
		y = ebiten.StandardGamepadAxisValue(id, ebiten.StandardGamepadAxisLeftStickVertical)
	}
	stick := [len(bindings)]bool{control.Up: y < -0.6, control.Down: y > 0.6, control.Left: x < -0.6, control.Right: x > 0.6}
	pressed := control.Button(-1)
	for i, binding := range bindings {
		button := control.Button(i)
		down := ebiten.IsKeyPressed(binding.key) || (connected && ebiten.IsStandardGamepadButtonPressed(id, binding.button))
		if !down && !stick[i] {
			c.held[i] = 0
			continue
		}
		// Never submit from a held button when a controller reconnects.
		c.held[i]++
		repeat := (button == control.Up || button == control.Down) && m.Confirm == nil &&
			c.held[i] >= 24 && c.held[i]%6 == 0
		if !changed && (c.held[i] == 1 || repeat) && pressed < 0 {
			pressed = button
		}
	}
	return pressed
}

const visibleLines = 12

// Wrap long log entries at the report's monospace column limit. Do this
// once per report, not each time the player scrolls a line.
func reportLines(report string) []string {
	const columns = 63
	var lines []string
	for line := range strings.SplitSeq(strings.ReplaceAll(report, "\t", "    "), "\n") {
		runes := []rune(line)
		for len(runes) > columns {
			lines = append(lines, string(runes[:columns]))
			runes = runes[columns:]
		}
		lines = append(lines, string(runes))
	}
	return lines
}
