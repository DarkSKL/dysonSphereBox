package industryplan

import (
	"context"
	"errors"
	"math"
	"testing"

	"DysonSphereBox/helper/quant"
)

func TestExpansionBoundsGProbeSequence(t *testing.T) {
	const initial = 1.109375
	b := expansionBounds{low: initial, nearFirst: true}
	if got := b.next(initial); got != 1.21875 {
		t.Fatalf("second probe = %.12g, want recorded G 1.21875", got)
	}
	b.high = 1.21875
	if got := b.next(b.high); got != 1.1640625 {
		t.Fatalf("third probe = %.12g, want recorded G 1.1640625", got)
	}
	b.high = 1.1640625
	next := b.next(b.high)
	if next != initial*1.02 || b.closed() {
		t.Fatalf("first narrow probe = %.12g, bracket %+v", next, b)
	}
	// 2263.125 不在 G/I 实测轨迹中；以下两种结果仅核对收敛逻辑。
	failed := expansionBounds{low: b.low, high: next, nearFirst: true}
	if !failed.closed() {
		t.Fatalf("real failure must close the bracket: %+v", failed)
	}
	b.low = next
	bothWays := b.next(next)
	if !(bothWays > b.low && bothWays < b.high) {
		t.Fatalf("next success/failure closure point left bracket: %.12g %v", bothWays, b)
	}
	pass := expansionBounds{low: bothWays, high: b.high, nearFirst: true}
	fail := expansionBounds{low: b.low, high: bothWays, nearFirst: true}
	if !pass.closed() || !fail.closed() {
		t.Fatalf("expected a closing result on either outcome: pass=%+v fail=%+v", pass, fail)
	}
}

func TestExpansionBoundsNarrowBracketAlwaysClosesInTwoTrials(t *testing.T) {
	for _, low := range []float64{1, 1.109375, 1.125, 2, 16, 32.5} {
		for i := 0; i <= 4096; i++ {
			high := low * (1.02 + .04*float64(i)/4096)
			for outcomeBits := 0; outcomeBits <= 3; outcomeBits++ {
				b := expansionBounds{low: low, high: high, nearFirst: true}
				for trial := 0; trial < 2 && !b.closed(); trial++ {
					at := b.next(high)
					if !(b.low < at && at < b.high && !math.IsNaN(at)) {
						t.Fatalf("trial outside bracket: %+v %g", b, at)
					}
					if outcomeBits&(1<<trial) != 0 {
						b.low = at
					} else {
						b.high = at
					}
				}
				if !b.closed() {
					t.Fatalf("not closed: start %.12g %.12g; outcomes %b; end %+v", low, high, outcomeBits, b)
				}
			}
		}
	}
}

func TestDevelopmentCancellationDoesNotPublishCompletion(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req := Request{DevelopFully: true, CenterPlanetID: 101, Profile: "low",
		Quant: quant.Request{Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 30}}},
	}
	world := World{Planets: []Planet{{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true,
		Resources: []Resource{{ItemID: 1001, Kind: "solid", Count: 4}},
	}}}
	starts := 0
	out, err := Plan(ctx, req, world, func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
		return PlanetActual{Ports: site.Ports, Power: site.Power}, nil
	}, func(p Progress) {
		if p.Trace != nil && p.Trace.Kind == "consolidate-start" {
			starts++
			cancel()
		}
	})
	if starts != 1 || !errors.Is(err, context.Canceled) || out.Development != nil {
		t.Fatalf("cancellation was reported as successful completion: starts %d verified %v err %v", starts, out.Verified, err)
	}
}

// TestExpansionUpperRequiresCompleteFailure 核对资料和预算状态不能作为实际失败上界。
func TestExpansionUpperRequiresCompleteFailure(t *testing.T) {
	for _, tc := range []struct {
		trial Result
		want  bool
	}{
		{Result{Status: "infeasible"}, true},
		{Result{Status: "layout_not_found"}, true},
		{Result{Status: "layout_not_found", LimitStage: "assign"}, false},
		{Result{Status: "budget_exhausted", LimitStage: "resources"}, false},
		{Result{Status: "missing_data"}, false},
		{Result{}, false},
	} {
		if got := expansionCanSetUpper(tc.trial); got != tc.want {
			t.Fatalf("状态 %s、阶段 %s：上界资格 %v，应为 %v", tc.trial.Status, tc.trial.LimitStage, got, tc.want)
		}
	}
}
