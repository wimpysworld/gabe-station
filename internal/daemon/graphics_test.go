package daemon

import (
	"errors"
	"slices"
	"testing"
)

func replayBoot(id int, mask []int, frameUS int) graphicsBoot {
	return graphicsBoot{
		Boot: id, Mask: mask, Enumerated: slices.Clone(mask), Dispatched: slices.Clone(mask),
		Compute: 42, Graphics: 255, Memory: 1024, CPU: 309240004608, FrameUS: frameUS,
		GPUC: 65, Throttled: new(false), Reset: new(false), Hang: new(false),
	}
}

func graphicsFixture() graphicsReplay {
	factory := []int{7, 7, 7, 7}
	r := graphicsReplay{
		Factory: factory, Safe: replayBoot(1, factory, 16000),
		Balanced:    replayBoot(10, []int{31, 31, 31, 15}, 14000),
		Performance: replayBoot(11, []int{31, 31, 31, 31}, 15000),
		Trial:       replayBoot(12, []int{31, 31, 31, 15}, 14000),
	}
	for i := range factory {
		for _, extra := range []int{8, 16} {
			mask := slices.Clone(factory)
			mask[i] |= extra
			r.Pairs = append(r.Pairs, replayBoot(len(r.Pairs)+2, mask, 16000))
		}
	}
	return r
}

func TestGraphicsPreserveObservedFactory(t *testing.T) {
	for _, start := range []struct {
		mask []int
		cus  int
	}{
		{[]int{11, 13, 14, 19}, 24},
		{[]int{31, 30, 31, 31}, 38},
		{[]int{31, 31, 31, 31}, 40},
	} {
		r := graphicsReplay{
			Factory: start.mask, Safe: replayBoot(1, start.mask, 16000),
			Balanced: replayBoot(2, []int{31, 31, 31, 15}, 14000),
			Trial:    replayBoot(3, start.mask, 16000),
		}
		g, err := r.evaluate()
		if err != nil || g.Active != start.cus || g.Balanced.Mask != [4]int(start.mask) || g.Safe.Mask != g.Balanced.Mask {
			t.Errorf("lost factory %v: %+v, %v", start.mask, g, err)
		}
	}
	for _, mask := range [][]int{{31, 31, 31}, {7, 7, 7, 7, 0}, {32, 31, 31, 31}, {-1, 31, 31, 31}} {
		r := graphicsFixture()
		r.Factory = mask
		if _, err := r.evaluate(); err == nil {
			t.Errorf("accepted malformed factory %v", mask)
		}
	}
}

func TestGraphicsCannotTradeFactoryBitsForFasterResults(t *testing.T) {
	r := graphicsFixture()
	r.Factory = []int{31, 30, 31, 31}
	r.Safe = replayBoot(1, r.Factory, 16000)
	r.Pairs = []graphicsBoot{replayBoot(2, r.Performance.Mask, 16000)}
	r.Trial = replayBoot(12, r.Performance.Mask, 15000)
	g, err := r.evaluate()
	if err != nil || g.Safe.Mask != [4]int(r.Factory) || g.Recommended != 40 || g.Balanced.Mask != [4]int(r.Performance.Mask) {
		t.Fatalf("the faster 38 drops a factory bit: %+v, %v", g, err)
	}
}

func TestGraphicsRankSustainedRuns(t *testing.T) {
	for _, run := range []struct {
		name                                     string
		balanced, performance, winner, qualified int
	}{
		{"slower maximum", 14000, 15000, 38, 40},
		{"faster maximum", 14000, 13000, 40, 40},
		{"no improvement", 16000, 17000, 24, 40},
		{"no frame time", 14000, 0, 38, 38},
		{"invalid frame time", 14000, 1, 38, 38},
	} {
		t.Run(run.name, func(t *testing.T) {
			r := graphicsFixture()
			r.Balanced.FrameUS, r.Performance.FrameUS = run.balanced, run.performance
			switch run.winner {
			case 24:
				r.Trial = replayBoot(12, r.Factory, 16000)
			case 40:
				r.Trial = replayBoot(12, r.Performance.Mask, 13500)
			}
			g, err := r.evaluate()
			if err != nil || g.Active != run.winner || g.Recommended != run.winner || g.Qualified != run.qualified ||
				g.Maximum != 40 || g.Balanced.Mask != [4]int(r.Trial.Mask) || g.Balanced.FrameUS != r.Trial.FrameUS ||
				g.Performance.Reason == "" && g.Performance.FrameUS != run.performance {
				t.Fatalf("ranked by count rather than sustained frame time: %+v, %v", g, err)
			}
		})
	}
}

func TestGraphicsRejectTrialSlowerThanAnotherMask(t *testing.T) {
	r := graphicsFixture()
	r.Performance.FrameUS = 13000
	r.Trial = replayBoot(12, r.Performance.Mask, 15000)
	g, err := r.evaluate()
	if !errors.Is(err, combinedGraphicsFailed) || g.Active != 24 || g.Recommended != 24 || g.Qualified != 24 || len(g.Excluded) != 0 {
		t.Fatalf("40 CU lost to 38 CU without restoring Safe: %+v, %v", g, err)
	}
}

func TestGraphicsRejectFailingPair(t *testing.T) {
	for _, fault := range []string{"wrong compute", "wrong graphics", "wrong memory", "enumeration", "dispatch", "reset", "hang", "heat", "throttle", "two extras", "same boot"} {
		t.Run(fault, func(t *testing.T) {
			r := graphicsFixture()
			b := &r.Pairs[7]
			switch fault {
			case "wrong compute":
				b.Compute++
			case "wrong graphics":
				b.Graphics++
			case "wrong memory":
				b.Memory++
			case "enumeration":
				b.Enumerated = r.Factory
			case "dispatch":
				b.Dispatched = r.Factory
			case "reset":
				b.Reset = new(true)
			case "hang":
				b.Hang = new(true)
			case "heat":
				b.GPUC = 95
			case "throttle":
				b.Throttled = new(true)
			case "two extras":
				*b = replayBoot(b.Boot, []int{7, 7, 7, 31}, 16000)
			case "same boot":
				b.Boot = r.Performance.Boot
			}
			r.Performance.FrameUS = 12000
			g, err := r.evaluate()
			if err != nil || g.Qualified != 38 || g.Recommended != 38 || g.Performance.Reason == "" ||
				len(g.Excluded) != 1 || g.Excluded[0].Group != 3 || g.Excluded[0].Bit != 4 || g.Excluded[0].Reason == "" {
				t.Fatalf("did not isolate failing pair: %+v, %v", g, err)
			}
		})
	}
}

func TestGraphicsCombinedFaultCannotBlamePairs(t *testing.T) {
	r := graphicsFixture()
	r.Performance.FrameUS, r.Performance.CPU = 12000, 0
	g, err := r.evaluate()
	if err != nil || g.Active != 38 || g.Qualified != 38 || g.Performance.Reason == "" ||
		g.Performance.CUs != 0 || g.Performance.FrameUS != 0 || len(g.Excluded) != 0 {
		t.Fatalf("unstable maximum displaced a tested combination: %+v, %v", g, err)
	}
	r.Balanced = graphicsBoot{}
	r.Trial = replayBoot(12, r.Factory, 16000)
	if g, err = r.evaluate(); err != nil || g.Recommended != 24 || g.Qualified != 24 {
		t.Fatalf("inferred a subset pass: %+v, %v", g, err)
	}
	r = graphicsFixture()
	r.Trial.Graphics++
	if g, err = r.evaluate(); err == nil || g.Active != 24 || g.Recommended != 24 || g.Qualified != 24 || len(g.Excluded) != 0 {
		t.Fatalf("failed trial did not restore Safe: %+v, %v", g, err)
	}
}
