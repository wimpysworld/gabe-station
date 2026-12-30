package main

import (
	"image"
	"image/color"
	"math"
	"strings"

	"github.com/guigui-gui/guigui/basicwidget"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"

	"github.com/wimpysworld/gabe-station/internal/control"
)

// The mark's gold is reserved for focus. Cyan and pink distinguish
// service information and errors without changing the focus colour.
var (
	ground = color.RGBA{0x10, 0x0e, 0x23, 0xff}
	ink    = color.RGBA{0x1b, 0x16, 0x38, 0xff}
	panel  = color.RGBA{0x25, 0x20, 0x46, 0xff}
	raised = color.RGBA{0x3a, 0x31, 0x70, 0xff}
	rule   = color.RGBA{0x49, 0x42, 0x6a, 0xff}
	white  = color.RGBA{0xfa, 0xf8, 0xff, 0xff}
	soft   = color.RGBA{0xc5, 0xbf, 0xdd, 0xff}
	dim    = color.RGBA{0xa6, 0x9e, 0xc1, 0xff}
	gold   = color.RGBA{0xff, 0xb9, 0x38, 0xff}
	cyan   = color.RGBA{0x38, 0xd6, 0xf5, 0xff}
	pink   = color.RGBA{0xff, 0x80, 0xab, 0xff}
)

// The model scales the focus geometry. Rasterise type and paths at that
// same scale, directly onto the display rather than enlarging a 720p image.
type canvas struct {
	dst   *ebiten.Image
	w, h  int
	scale float64
	focus image.Rectangle
}

func (v canvas) rect(x, y, w, h int) image.Rectangle {
	return control.Scale(v.w, v.h, image.Rect(x, y, x+w, y+h))
}

func (v canvas) px(n int) int { return int(math.Round(float64(n) * v.scale)) }

func (v canvas) box(r image.Rectangle, radius int, fill color.RGBA) {
	if radius == 0 {
		vector.FillRect(v.dst, float32(r.Min.X), float32(r.Min.Y), float32(r.Dx()), float32(r.Dy()), fill, false)
		return
	}
	x, y := float32(r.Min.X), float32(r.Min.Y)
	w, h := float32(r.Max.X), float32(r.Max.Y)
	d := float32(v.px(radius))
	var path vector.Path
	path.MoveTo(x+d, y)
	path.LineTo(w-d, y)
	path.QuadTo(w, y, w, y+d)
	path.LineTo(w, h-d)
	path.QuadTo(w, h, w-d, h)
	path.LineTo(x+d, h)
	path.QuadTo(x, h, x, h-d)
	path.LineTo(x, y+d)
	path.QuadTo(x, y, x+d, y)
	path.Close()
	op := vector.DrawPathOptions{AntiAlias: true}
	op.ColorScale.ScaleWithColor(fill)
	vector.FillPath(v.dst, &path, nil, &op)
}

func (v canvas) button(r image.Rectangle, bg color.RGBA) color.RGBA {
	if r == v.focus {
		v.box(r, 14, gold)
		return ink
	}
	v.box(r, 14, bg)
	return white
}

func (v canvas) face(size, weight int) *text.GoTextFace {
	f := &text.GoTextFace{Source: basicwidget.DefaultFaceSourceEntry().FaceSource, Size: float64(size) * v.scale}
	f.SetVariation(text.MustParseTag("wght"), float32(weight))
	return f
}

func (v canvas) label(s string, x, y, width, size, weight int, fg color.RGBA, align text.Align) {
	f := v.face(size, weight)
	s = strings.ReplaceAll(s, "\n", " ")
	if limit := float64(v.px(width)); text.AdvanceAt(s, len(s), f) > limit {
		r := []rune(s)
		lo, hi := 0, len(r)
		for lo+1 < hi {
			mid := (lo + hi) / 2
			short := string(r[:mid]) + "…"
			if text.AdvanceAt(short, len(short), f) > limit {
				hi = mid
			} else {
				lo = mid
			}
		}
		s = string(r[:lo]) + "…"
	}
	p := v.rect(x, y, 0, 0).Min
	var op text.DrawOptions
	op.PrimaryAlign, op.SecondaryAlign = align, text.AlignCenter
	op.GeoM.Translate(float64(p.X), float64(p.Y))
	op.ColorScale.ScaleWithColor(fg)
	text.Draw(v.dst, s, f, &op)
}

func (v canvas) line(x1, y1, x2, y2 int, fg color.RGBA) {
	a, b := v.rect(x1, y1, 0, 0).Min, v.rect(x2, y2, 0, 0).Min
	vector.StrokeLine(v.dst, float32(a.X), float32(a.Y), float32(b.X), float32(b.Y), float32(2.6*v.scale), fg, true)
}

func (v canvas) icon(page control.Page, x, y int, fg color.RGBA) {
	stroke := func(a, b, c, d int) { v.line(x+a, y+b, x+c, y+d, fg) }
	switch page {
	case control.Overview:
		for _, dx := range []int{-13, 2} {
			for _, dy := range []int{-13, 2} {
				v.box(v.rect(x+dx, y+dy, 11, 11), 3, fg)
			}
		}
	case control.Updates:
		stroke(0, -14, 0, 5)
		stroke(-8, -3, 1, 6)
		stroke(-1, 6, 8, -3)
		stroke(-12, 5, -12, 12)
		stroke(-13, 12, 13, 12)
		stroke(12, 12, 12, 5)
	case control.Recovery:
		p := v.rect(x, y, 0, 0).Min
		vector.StrokeCircle(v.dst, float32(p.X), float32(p.Y), float32(12*v.scale), float32(2.6*v.scale), fg, true)
		stroke(0, -8, 0, 1)
		stroke(-1, 0, 6, 5)
	case control.Hardware:
		r := v.rect(x-10, y-10, 20, 20)
		vector.StrokeRect(v.dst, float32(r.Min.X), float32(r.Min.Y), float32(r.Dx()), float32(r.Dy()), float32(2.6*v.scale), fg, true)
		v.box(v.rect(x-5, y-5, 10, 10), 2, fg)
		for _, n := range []int{-5, 5} {
			for _, side := range []int{-1, 1} {
				stroke(n, 10*side, n, 15*side)
				stroke(10*side, n, 15*side, n)
			}
		}
	case control.Diagnostics:
		stroke(-15, 0, -7, 0)
		stroke(-8, 1, -3, -12)
		stroke(-3, -12, 4, 12)
		stroke(4, 12, 9, -1)
		stroke(8, 0, 16, 0)
	case control.Cooling:
		p := v.rect(x-3, y+8, 0, 0).Min
		vector.StrokeCircle(v.dst, float32(p.X), float32(p.Y), float32(6*v.scale), float32(2.6*v.scale), fg, true)
		stroke(-7, 3, -7, -13)
		stroke(-8, -13, 2, -13)
		stroke(1, -13, 1, 3)
		stroke(6, -10, 12, -10)
		stroke(6, -4, 10, -4)
	case control.Graphics:
		r := v.rect(x-14, y-12, 28, 19)
		vector.StrokeRect(v.dst, float32(r.Min.X), float32(r.Min.Y), float32(r.Dx()), float32(r.Dy()), float32(2.6*v.scale), fg, true)
		stroke(0, 7, 0, 13)
		stroke(-8, 13, 8, 13)
	}
}
