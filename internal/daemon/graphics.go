package daemon

import (
	"math/bits"
	"slices"

	"github.com/wimpysworld/gabe-station/internal/station"
)

// Each record replays a separate simulated boot, not a live change of mask.
type graphicsReplay struct {
	Factory     []int          `json:"factory"`
	Safe        graphicsBoot   `json:"safe"`
	Pairs       []graphicsBoot `json:"pairs"`
	Balanced    graphicsBoot   `json:"balanced"`
	Performance graphicsBoot   `json:"performance"`
	Trial       graphicsBoot   `json:"trial"`
}

type graphicsBoot struct {
	Boot       int   `json:"boot"`
	Mask       []int `json:"mask"`
	Enumerated []int `json:"enumerated"`
	Dispatched []int `json:"dispatched"`
	Compute    int   `json:"compute"`
	Graphics   int   `json:"graphics"`
	Memory     int   `json:"memory"`
	CPU        int64 `json:"cpu"`
	FrameUS    int   `json:"frameUs"`
	GPUC       int   `json:"gpuC"`
	Throttled  *bool `json:"throttled"`
	Reset      *bool `json:"reset"`
	Hang       *bool `json:"hang"`
}

func unsafeTemperature(celsius int) bool {
	return celsius < 1 || celsius >= 95
}

func (b graphicsBoot) fault(combined bool) string {
	switch {
	case !slices.Equal(b.Enumerated, b.Mask):
		return "enumeration mismatch"
	case !slices.Equal(b.Dispatched, b.Mask):
		return "dispatch mismatch"
	case b.Reset == nil || b.Hang == nil || b.Throttled == nil:
		return "missing readings"
	case *b.Reset:
		return "GPU reset"
	case *b.Hang:
		return "GPU hang"
	case unsafeTemperature(b.GPUC):
		return "unsafe temperature"
	case *b.Throttled:
		return "thermal throttling"
	case b.Compute != 42:
		return "compute failed"
	case b.Graphics != 255:
		return "graphics failed"
	case b.Memory != 1024:
		return "memory failed"
	case combined && b.CPU != 309240004608:
		return "CPU failed"
	case combined && (b.FrameUS < 1000 || b.FrameUS > 1_000_000):
		return "invalid frame time"
	}
	return ""
}

// Decode into a slice first. JSON decoding into an array pads or truncates it.
func graphicsMask(values []int) [4]int {
	if len(values) != 4 {
		return [4]int{}
	}
	for _, n := range values {
		if n < 0 || n > 31 {
			return [4]int{}
		}
	}
	return [4]int(values)
}

func computeUnits(mask [4]int) int {
	count := 0
	for _, n := range mask {
		count += 2 * bits.OnesCount(uint(n))
	}
	return count
}

func (r graphicsReplay) factory() [4]int {
	mask := graphicsMask(r.Factory)
	if computeUnits(mask) < 24 {
		return [4]int{}
	}
	return mask
}

func (r graphicsReplay) baseline() *station.Graphics {
	mask := r.factory()
	if mask == [4]int{} {
		return nil
	}
	n := computeUnits(mask)
	return &station.Graphics{
		Active: n, Qualified: n, Recommended: n, Maximum: 40,
		Safe:        station.GraphicsProfile{Mask: mask, CUs: n},
		Balanced:    station.GraphicsProfile{Reason: "not qualified"},
		Performance: station.GraphicsProfile{Reason: "not qualified"},
		Excluded:    []station.PairExclusion{},
	}
}

const combinedGraphicsFailed = refusal("combined graphics failed")

func (r graphicsReplay) candidate() (*station.Graphics, error) {
	return r.rank(false)
}

func (r graphicsReplay) evaluate() (*station.Graphics, error) {
	return r.rank(true)
}

func (r graphicsReplay) rank(final bool) (*station.Graphics, error) {
	g := r.baseline()
	if g == nil || len(r.Pairs) > (g.Maximum-g.Active)/2 {
		return g, combinedGraphicsFailed
	}
	boots := map[int]int{}
	for _, b := range []graphicsBoot{r.Safe, r.Balanced, r.Performance} {
		boots[b.Boot]++
	}
	pairs := map[[4]int]graphicsBoot{}
	for _, b := range r.Pairs {
		boots[b.Boot]++
		mask := graphicsMask(b.Mask)
		if _, duplicate := pairs[mask]; duplicate {
			return g, combinedGraphicsFailed
		}
		pairs[mask] = b
	}
	check := func(b graphicsBoot, combined bool) string {
		if b.Boot <= 0 || boots[b.Boot] != 1 {
			return "no independent boot"
		}
		return b.fault(combined)
	}
	factory := g.Safe.Mask
	if graphicsMask(r.Safe.Mask) != factory || check(r.Safe, true) != "" {
		return g, combinedGraphicsFailed
	}
	g.Safe.FrameUS = r.Safe.FrameUS
	usable := factory
	for group, original := range factory {
		for bit := range 5 {
			if original&(1<<bit) != 0 {
				continue
			}
			mask := factory
			mask[group] |= 1 << bit
			if reason := check(pairs[mask], false); reason != "" {
				g.Excluded = append(g.Excluded, station.PairExclusion{Group: group, Bit: bit, Reason: reason})
				continue
			}
			usable[group] |= 1 << bit
		}
	}

	// A passing mask says nothing about any subset. Rank only full combined runs.
	profile := func(b graphicsBoot) station.GraphicsProfile {
		if reason := check(b, true); reason != "" {
			return station.GraphicsProfile{Reason: reason}
		}
		mask := graphicsMask(b.Mask)
		if mask == factory {
			return station.GraphicsProfile{Reason: "factory mask"}
		}
		for i, n := range mask {
			if n&factory[i] != factory[i] || n&^usable[i] != 0 {
				return station.GraphicsProfile{Reason: "unavailable mask"}
			}
		}
		return station.GraphicsProfile{Mask: mask, CUs: computeUnits(mask), FrameUS: b.FrameUS}
	}
	g.Balanced, g.Performance = g.Safe, profile(r.Performance)
	contenders := []station.GraphicsProfile{profile(r.Balanced), g.Performance}
	for _, p := range contenders {
		g.Qualified = max(g.Qualified, p.CUs)
		if p.Reason == "" && p.FrameUS < g.Balanced.FrameUS {
			g.Balanced = p
		}
	}
	g.Recommended, g.Active = g.Balanced.CUs, g.Balanced.CUs
	if !final {
		return g, nil
	}

	b := r.Trial
	if graphicsMask(b.Mask) != g.Balanced.Mask || b.fault(true) != "" ||
		b.Boot <= 0 || b.Boot == r.Safe.Boot || b.Boot == r.Balanced.Boot || b.Boot == r.Performance.Boot ||
		g.Active > g.Safe.CUs && b.FrameUS >= g.Safe.FrameUS {
		return r.baseline(), combinedGraphicsFailed
	}
	for _, pair := range r.Pairs {
		if b.Boot == pair.Boot {
			return r.baseline(), combinedGraphicsFailed
		}
	}
	for _, p := range contenders {
		if p.Reason == "" && p.Mask != g.Balanced.Mask && p.FrameUS < b.FrameUS {
			return r.baseline(), combinedGraphicsFailed
		}
	}
	g.Balanced.FrameUS = b.FrameUS
	return g, nil
}
