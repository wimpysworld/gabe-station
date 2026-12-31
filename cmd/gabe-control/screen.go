package main

import (
	"cmp"
	"fmt"
	"image/color"
	"strings"

	"github.com/guigui-gui/guigui"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"

	"github.com/wimpysworld/gabe-station/internal/control"
	"github.com/wimpysworld/gabe-station/internal/station"
)

func (c *centre) Draw(_ *guigui.Context, bounds *guigui.WidgetBounds, dst *ebiten.Image) {
	m := c.model
	w, h := bounds.Bounds().Dx(), bounds.Bounds().Dy()
	v := canvas{dst: dst, w: w, h: h, focus: m.Bounds(w, h)}
	v.scale = float64(v.rect(0, 0, 1280, 720).Dx()) / 1280
	dst.Fill(ground)
	v.header(m)
	v.navigation(m.Page, m.LastPage())
	v.label(m.Page.String(), 392, 166, 540, 38, 730, white, text.AlignStart)
	if len(m.Actions) > 0 {
		v.actions(m)
		if m.Page == control.Updates {
			c.releaseNotes(v)
		}
	} else {
		r := control.PanelBounds(w, h)
		if v.focus == r {
			v.box(r.Inset(-v.px(4)), 19, gold)
		}
		v.box(r, 16, panel)
		switch {
		case !m.Online && (m.Page != control.Diagnostics || m.Report == ""):
			v.label("Waiting for the console service…", 808, 382, 768, 24, 540, soft, text.AlignCenter)
		case m.Page == control.Diagnostics:
			c.diagnostics(v)
		case m.Page == control.Overview:
			v.overview(m.Status)
		case m.Page == control.Hardware:
			v.label("No profiles or tests available.", 808, 382, 768, 24, 540, soft, text.AlignCenter)
		case m.Page == control.Cooling && m.Status.Cooling != nil:
			v.cooling(m.Status.Cooling)
		case m.Page == control.Graphics:
			v.graphics(m.Status)
		}
	}
	v.activity(m)
	if m.Confirm != nil {
		v.confirm(*m.Confirm)
	}
	c.prompts(v)
}

// The updater reports one word followed by the release, where applicable.
func updateStatus(update string) string {
	state, version, _ := strings.Cut(update, " ")
	switch state {
	case "available", "current", "staged", "rejected", "unconfirmed":
		return "Release " + version + " " + state
	case "downloading":
		return "Downloading release " + version
	case "failed":
		return "Update to release " + version + " failed"
	case "offline":
		return "Update server unreachable"
	case "refused":
		return "Update check refused"
	}
	return update
}

func (v canvas) header(m *control.Model) {
	v.box(v.rect(0, 0, 1280, 112), 0, ink)
	v.label("Gabe Station", 128, 56, 216, 30, 760, white, text.AlignStart)
	v.box(v.rect(361, 40, 2, 32), 0, rule)
	v.label("Control Centre", 392, 56, 400, 26, 550, soft, text.AlignStart)
	status, fg, y := "Service connected", cyan, 56
	cpu := m.Status.CPU
	if !m.Online {
		status, fg = "Connecting…", pink
	} else if cpu != nil && (cpu.PowerOffRequired || m.Page == control.Overview || m.Page == control.Hardware || m.Page == control.Graphics) {
		active := "unknown"
		if cpu.Active != 0 {
			active = fmt.Sprintf("%d active", cpu.Active)
		}
		qualified := "Not qualified for 8 cores"
		if cpu.Qualified {
			qualified = "Qualified for 8 cores"
		}
		v.label("Simulated CPU cores: "+active+"   ·   "+qualified, 1224, 39, 630, 21, 620, white, text.AlignEnd)
		y = 73
		if cpu.PowerOffRequired {
			status, fg = "A restart cannot restore six cores. Power off fully to retry.", pink
		}
	}
	v.label(status, 1224, y, 630, 20, 580, fg, text.AlignEnd)
}

func (v canvas) navigation(current, last control.Page) {
	for page := control.Overview; page <= last; page++ {
		r := control.MenuBounds(v.w, v.h, int(page))
		fg := soft
		y := 174 + int(page)*68
		if page == current {
			fg = v.button(r, raised)
			v.line(306, y-7, 314, y+1, fg)
			v.line(314, y-1, 306, y+7, fg)
		}
		v.icon(page, 86, y, fg)
		v.label(page.String(), 120, y, 178, 24, 620, fg, text.AlignStart)
	}
}

func (v canvas) overview(s station.Status) {
	if s.Simulated {
		v.label("VM   ·   Simulated hardware", 1224, 166, 600, 20, 570, cyan, text.AlignEnd)
	}
	releases := [...]struct{ title, version string }{
		{"Running now", cmp.Or(s.Release, "Unavailable")},
		{"Next start", cmp.Or(s.Next, "Unavailable")},
		{"Previous release", s.Previous},
	}
	for i, release := range releases {
		x := 422 + i*276
		v.label(release.title, x, 235, 232, 20, 530, soft, text.AlignStart)
		v.label(cmp.Or(release.version, "None"), x, 276, 228, 34, 710, white, text.AlignStart)
		if i > 0 {
			v.box(v.rect(x-30, 232, 1, 60), 0, rule)
		}
	}
	summary := s.Summary()
	rows := [...]struct{ title, value string }{
		{"Game storage", summary.Storage},
		{"Release status", summary.Boot},
		{"Failed units", summary.FailedUnits},
		{"Update status", cmp.Or(updateStatus(s.Update), "Not checked")},
		{"Hardware profile", s.Profile},
	}
	for i, row := range rows {
		y := 306 + i*40
		v.box(v.rect(422, y, 772, 1), 0, rule)
		v.label(row.title, 422, y+20, 270, 21, 500, soft, text.AlignStart)
		v.label(row.value, 1194, y+20, 500, 22, 640, white, text.AlignEnd)
	}
	v.box(v.rect(422, 506, 772, 1), 0, rule)
	v.label(summary.Advice+" Open Diagnostics for details.", 422, 530, 772, 20, 570, cyan, text.AlignStart)
}

func (v canvas) cooling(c *station.Cooling) {
	reading := func(value *int, unit string) string {
		if value == nil {
			return "Missing"
		}
		return fmt.Sprintf("%d%s", *value, unit)
	}
	yesNo := func(value *bool) string {
		if value == nil {
			return "Unknown"
		}
		if *value {
			return "Yes"
		}
		return "No"
	}
	memory := "Factory"
	if c.MemoryMiB == 512 {
		memory = "512 MiB dynamic"
	} else if c.MemoryMiB != 0 {
		memory = fmt.Sprintf("%d GiB", c.MemoryMiB/1024)
	}

	info := "Simulated   ·   Board: " + cmp.Or(c.Board, "unknown") + "   ·   Firmware: " + cmp.Or(c.Firmware, "unknown")
	v.label(info, 1224, 166, 600, 20, 570, cyan, text.AlignEnd)
	for i, item := range [...]struct{ title, value, detail string }{
		{"CPU temperature", reading(c.CPUC, " °C"), "Clock: " + reading(c.CPUMHz, " MHz")},
		{"GPU temperature", reading(c.GPUC, " °C"), "Clock: " + reading(c.GPUMHz, " MHz")},
		{"Fan speed", reading(c.FanRPM, " RPM"), "Owner: " + cmp.Or(c.FanOwner, "Unknown")},
	} {
		x := 422 + i*276
		v.label(item.title, x, 235, 232, 20, 530, soft, text.AlignStart)
		v.label(item.value, x, 273, 232, 34, 710, white, text.AlignStart)
		v.label(item.detail, x, 308, 232, 20, 530, soft, text.AlignStart)
		if i > 0 {
			v.box(v.rect(x-30, 232, 1, 80), 0, rule)
		}
	}
	for i, item := range [...]struct{ title, value string }{
		{"Governor", c.Governor},
		{"Memory split", memory},
		{"Utilisation", reading(c.Utilisation, "%")},
		{"Power draw", reading(c.PowerW, " W")},
		{"Throttling", yesNo(c.Throttled)},
		{"Modified firmware", yesNo(c.Modified)},
		{"Frequency fix", c.FrequencyFix},
		{"Idle fix", c.IdleFix},
	} {
		x, y := 422+i%2*408, 330+i/2*43
		v.box(v.rect(x, y, 364, 1), 0, rule)
		v.label(item.title, x, y+22, 202, 20, 500, soft, text.AlignStart)
		v.label(cmp.Or(item.value, "Unknown"), x+364, y+22, 190, 21, 640, white, text.AlignEnd)
	}
	v.box(v.rect(422, 502, 772, 1), 0, rule)
	message, fg := "Choose Hardware to apply a profile or run a test.", soft
	if c.Reason != "" {
		message, fg = "Tuning blocked: "+c.Reason, pink
	}
	v.label(message, 422, 529, 772, 21, 600, fg, text.AlignStart)
}

func (v canvas) graphics(s station.Status) {
	g := s.Graphics
	v.label("Simulated compute units (CUs)", 1224, 166, 600, 20, 570, cyan, text.AlignEnd)
	for i, item := range [...]struct {
		title string
		count int
	}{
		{"Active", g.Active},
		{"Qualified", g.Qualified},
		{"Recommended", g.Recommended},
		{"Maximum", g.Maximum},
	} {
		x := 422 + i*198
		v.label(item.title, x, 244, 178, 20, 530, soft, text.AlignStart)
		v.label(fmt.Sprint(item.count), x, 287, 178, 36, 710, white, text.AlignStart)
	}
	for i, item := range [...]struct {
		name    string
		profile station.GraphicsProfile
	}{
		{"Safe", g.Safe},
		{"Balanced", g.Balanced},
		{"Performance", g.Performance},
	} {
		y := 326 + i*58
		v.box(v.rect(422, y, 772, 1), 0, rule)
		v.label(item.name, 422, y+29, 232, 22, 600, white, text.AlignStart)
		p := item.profile
		if p.CUs > 0 {
			v.label(fmt.Sprintf("%d CUs", p.CUs), 772, y+29, 110, 22, 640, white, text.AlignEnd)
		}
		result := cmp.Or(p.Reason, "no frame time")
		if p.Reason == "" && p.FrameUS > 0 {
			result = fmt.Sprintf("%g ms per frame", float64(p.FrameUS)/1000)
		}
		v.label(result, 1194, y+29, 394, 22, 500, soft, text.AlignEnd)
	}
	v.box(v.rect(422, 500, 772, 1), 0, rule)
	detail := "Shorter frame times are better."
	switch {
	case s.CPU != nil && s.CPU.PowerOffRequired:
		detail = "After a full power-off, hold Space at startup and choose (Safe)."
	case len(g.Excluded) > 0:
		detail = fmt.Sprintf("Excluded pairs: %d. See Diagnostics for details.", len(g.Excluded))
	case g.Safe.FrameUS == 0:
		detail = "Only a successful test can qualify more compute units."
	}
	v.label(detail, 422, 528, 772, 20, 530, soft, text.AlignStart)
}

func (v canvas) actions(m *control.Model) {
	var info string
	colour := cyan
	switch m.Page {
	case control.Updates:
		info = updateStatus(m.Status.Update)
	case control.Hardware:
		if c := m.Status.Cooling; c != nil && c.Reason != "" {
			info, colour = "Tuning blocked: "+c.Reason, pink
		} else if m.Status.Trial {
			info = "Unavailable during a trial"
		} else if m.Status.Profile != "" {
			info = "Active profile: " + m.Status.Profile
		}
	case control.Recovery:
		if m.Status.Previous != "" {
			v.label("A rollback changes the next start. It does not restart the console.", 392, 336, 832, 21, 480, soft, text.AlignStart)
			v.label("The updater will skip the rejected release.", 392, 369, 832, 21, 480, soft, text.AlignStart)
		}
	}
	v.label(info, 1224, 166, 600, 22, 570, colour, text.AlignEnd)
	offset := m.ActionOffset()
	for i, a := range m.Actions[offset:min(len(m.Actions), offset+4)] {
		r := m.ActionBounds(v.w, v.h, i)
		fg, sub := v.button(r, panel), soft
		if r == v.focus {
			sub = ink
		} else if a.Disabled {
			fg, sub = dim, dim
		}
		if m.Page == control.Updates {
			y := 233 + i*60
			v.label(a.Label, 416, y, 212, 22, 680, fg, text.AlignStart)
			description := a.Description
			if a.Disabled {
				description = "Unavailable"
			}
			v.label(description, 640, y, 560, 19, 480, sub, text.AlignStart)
			continue
		}
		y := 247 + i*90
		v.label(a.Label, 416, y-14, 636, 23, 680, fg, text.AlignStart)
		v.label(a.Description, 416, y+15, 780, 19, 480, sub, text.AlignStart)
		if a.Disabled {
			v.label("Unavailable", 1200, y-14, 142, 18, 620, fg, text.AlignEnd)
		}
	}
	if len(m.Actions) > 4 {
		v.label(fmt.Sprintf("%d of %d", m.Focus+1, len(m.Actions)), 1224, 596, 168, 19, 600, soft, text.AlignEnd)
	}
}

func (c *centre) releaseNotes(v canvas) {
	s := c.model.Status
	draw := func(title, notes string, y int) {
		v.label(title, 392, y, 832, 21, 650, cyan, text.AlignStart)
		p := v.rect(392, y+14, 0, 0).Min
		var op text.DrawOptions
		op.GeoM.Translate(float64(p.X), float64(p.Y))
		op.LineSpacing = 24 * v.scale
		op.ColorScale.ScaleWithColor(white)
		f := &text.GoTextFace{Source: c.mono, Size: 20 * v.scale}
		text.Draw(v.dst, cmp.Or(notes, "Release notes unavailable"), f, &op)
	}
	draw("Installed release "+s.Release, s.ReleaseNotes, 402)
	state, version, _ := strings.Cut(s.Update, " ")
	switch state {
	case "available":
		draw("Offered release "+version, s.UpdateNotes, 484)
	case "staged":
		draw("Staged release "+version, s.UpdateNotes, 484)
	}
}

func (c *centre) diagnostics(v canvas) {
	if c.model.Report == "" {
		v.label("Console report", 422, 266, 752, 28, 680, white, text.AlignStart)
		if !c.model.Menu && c.model.Err != nil {
			v.label("Report unavailable. Try again or return to the menu.", 422, 320, 752, 22, 480, soft, text.AlignStart)
			return
		}
		v.label("Read system details and logs from this console.", 422, 320, 752, 22, 480, soft, text.AlignStart)
		v.label("The service removes private data. Check before sharing.", 422, 356, 752, 22, 480, soft, text.AlignStart)
		v.label(c.model.Status.Summary().Advice, 422, 428, 752, 22, 570, cyan, text.AlignStart)
		return
	}
	end := min(c.scroll+visibleLines, len(c.lines))
	v.label(fmt.Sprintf("Lines %d to %d of %d", c.scroll+1, end, len(c.lines)), 1224, 166, 500, 20, 520, soft, text.AlignEnd)
	f := &text.GoTextFace{Source: c.mono, Size: 20 * v.scale}
	p := v.rect(416, 226, 0, 0).Min
	var op text.DrawOptions
	op.GeoM.Translate(float64(p.X), float64(p.Y))
	op.LineSpacing = 26 * v.scale
	op.ColorScale.ScaleWithColor(white)
	text.Draw(v.dst, strings.Join(c.lines[c.scroll:end], "\n"), f, &op)
}

func (v canvas) activity(m *control.Model) {
	width := 832
	if len(m.Actions) > 4 {
		width -= 172
	}
	j := m.Status.Job
	q := m.Status.Qualification
	overview := (m.Page == control.Overview || m.Page == control.Graphics) && (j == nil || j.State != station.Running)
	showQualification := q != nil && q.Phase != "idle" && (q.Busy() || overview || (j == nil && m.Page == control.Hardware))
	y := 595
	if m.Err != nil {
		if !m.Online || (j == nil && !showQualification) {
			v.label(m.Err.Error(), 392, y, width, 21, 600, pink, text.AlignStart)
			return
		}
		v.label("Request failed: "+m.Err.Error(), 392, 578, width, 21, 600, pink, text.AlignStart)
		y = 606
	}
	fg := cyan
	var message string
	switch {
	case m.Busy:
		message = "Waiting for the console…"
	case showQualification:
		switch q.Phase {
		case "pending":
			message = "Restarting to test " + q.Candidate + "…"
		case "running":
			message = fmt.Sprintf("Testing %s under load   ·   Attempt %d", q.Candidate, q.Attempts)
		case "applying":
			message = "Applying profile: " + q.Candidate
		case "selected":
			message = "Selected manually: " + q.Candidate
		case "passed":
			message = "Qualification passed: " + q.LastPass
		case "failed":
			message, fg = "Safe profile   ·   Reason: "+q.Reason, pink
		}
	case j != nil:
		name := strings.TrimSpace(j.Operation + " " + j.Argument)
		switch j.State {
		case station.Running:
			message = "In progress: " + name
			if j.Progress >= 0 {
				message += fmt.Sprintf("   %d%%", j.Progress)
				v.box(v.rect(392, y+23, 640, 6), 3, rule)
				if j.Progress > 0 {
					v.box(v.rect(392, y+23, 640*j.Progress/100, 6), 3, cyan)
				}
			}
		case station.Done:
			message = "Completed: " + name
		case station.Failed:
			message, fg = "Failed: "+name, pink
		}
		if j.Result != "" && j.Result != j.State && j.Result != j.Argument {
			message += "   ·   " + j.Result
		}
	}
	v.label(message, 392, y, width, 21, 600, fg, text.AlignStart)
}

func (v canvas) confirm(a control.Action) {
	v.box(v.rect(0, 112, 1280, 530), 0, color.RGBA{4, 3, 14, 212})
	v.box(v.rect(256, 200, 768, 320), 22, panel)
	titleY, y, confirm := 258, 320, "Confirm"
	switch a.Method {
	case "Rollback":
		v.label("The updater will skip the rejected release.", 296, 354, 688, 22, 490, soft, text.AlignStart)
	case "Qualify":
		titleY, y, confirm = 240, 282, "Restart and test"
		v.label("Test simulated graphics, CPU and memory. Failure restores Safe.", 296, 314, 688, 22, 490, soft, text.AlignStart)
		v.label("If the VM hangs, power it off fully. A restart is not enough.", 296, 346, 688, 22, 490, pink, text.AlignStart)
		v.label("Hold Space as you start it again and choose (Safe).", 296, 378, 688, 22, 490, soft, text.AlignStart)
	}
	v.label(a.Label+"?", 296, titleY, 688, 32, 710, white, text.AlignStart)
	v.label(a.Description, 296, y, 688, 22, 490, soft, text.AlignStart)
	cancel := v.button(control.ConfirmBounds(v.w, v.h, false), raised)
	accept := v.button(control.ConfirmBounds(v.w, v.h, true), raised)
	v.label("Cancel", 460, 446, 288, 24, 670, cancel, text.AlignCenter)
	v.label(confirm, 820, 446, 288, 24, 670, accept, text.AlignCenter)
}

func (c *centre) prompts(v canvas) {
	m := c.model
	v.box(v.rect(0, 642, 1280, 78), 0, ink)
	move, selectLabel, back := "Navigate", "Select", "Back"
	switch {
	case m.Confirm != nil:
		move, back = "Choose", "Cancel"
	case m.Menu:
		selectLabel, back = "Open", "Exit"
	case m.Page == control.Diagnostics:
		move, selectLabel = "", ""
		if len(c.lines) > visibleLines {
			move = "Scroll"
		}
		if m.Online && !m.Busy {
			selectLabel = "Refresh"
			if m.Err != nil {
				selectLabel = "Retry"
			}
		}
	case len(m.Actions) == 0:
		move, selectLabel = "", ""
	default:
		if len(m.Actions) == 1 {
			move = ""
		}
		if m.Actions[m.Focus].Disabled || m.Busy {
			selectLabel = ""
		}
	}
	if !m.Connected {
		v.label("No controller connected", 52, 681, 460, 20, 500, soft, text.AlignStart)
	}
	x := 1224
	for _, p := range []struct{ key, pad, label string }{
		{"Esc", "B", back}, {"Enter", "A", selectLabel}, {"Arrows", "D-pad", move},
	} {
		if p.label == "" {
			continue
		}
		v.label(p.label, x, 681, 156, 21, 580, white, text.AlignEnd)
		x -= int(text.AdvanceAt(p.label, len(p.label), v.face(21, 580))/v.scale) + 14
		key := p.key
		if m.Connected {
			key = p.pad
		}
		width := int(text.AdvanceAt(key, len(key), v.face(19, 680))/v.scale) + 24
		fg := white
		if m.Connected && len(key) == 1 {
			width, fg = 36, ink
			p := v.rect(x-18, 681, 0, 0).Min
			vector.FillCircle(v.dst, float32(p.X), float32(p.Y), float32(v.px(18)), white, true)
		} else {
			v.box(v.rect(x-width, 663, width, 36), 9, raised)
		}
		v.label(key, x-width/2, 681, width, 19, 680, fg, text.AlignCenter)
		x -= width + 36
	}
}
