package control

import "image"

// Scale fits the 1280 by 720 layout into the display.
func Scale(w, h int, r image.Rectangle) image.Rectangle {
	width := min(w, h*1280/720)
	height := width * 720 / 1280
	return image.Rect(r.Min.X*width/1280, r.Min.Y*width/1280,
		r.Max.X*width/1280, r.Max.Y*width/1280).Add(image.Pt((w-width)/2, (h-height)/2))
}

func MenuBounds(w, h, index int) image.Rectangle {
	return Scale(w, h, image.Rect(48, 144, 340, 204).Add(image.Pt(0, 68*index)))
}

func PanelBounds(w, h int) image.Rectangle {
	return Scale(w, h, image.Rect(392, 208, 1224, 556))
}

func (m *Model) ActionBounds(w, h, index int) image.Rectangle {
	if m.Page == Updates {
		return Scale(w, h, image.Rect(392, 208, 1224, 258).Add(image.Pt(0, 60*index)))
	}
	return Scale(w, h, image.Rect(392, 208, 1224, 286).Add(image.Pt(0, 90*index)))
}

func ConfirmBounds(w, h int, accept bool) image.Rectangle {
	if accept {
		return Scale(w, h, image.Rect(656, 412, 984, 480))
	}
	return Scale(w, h, image.Rect(296, 412, 624, 480))
}

// ActionOffset is the first of up to four visible actions.
func (m *Model) ActionOffset() int { return max(0, m.Focus-3) }

// Bounds returns the focus rectangle in display pixels.
func (m *Model) Bounds(w, h int) image.Rectangle {
	switch {
	case m.Confirm != nil:
		return ConfirmBounds(w, h, m.Accept)
	case m.Menu:
		return MenuBounds(w, h, int(m.Page))
	case len(m.Actions) == 0:
		return PanelBounds(w, h)
	default:
		return m.ActionBounds(w, h, m.Focus-m.ActionOffset())
	}
}
