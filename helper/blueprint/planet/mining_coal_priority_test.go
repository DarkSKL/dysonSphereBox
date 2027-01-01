package planet

import (
	"slices"
	"testing"

	"DysonSphereBox/helper/industryplan"
)

// TestCoalFirstMiningFallback 检查备选不修改原合同，并保留其它矿种的顺序、数量和倍率。
func TestCoalFirstMiningFallback(t *testing.T) {
	mines := []industryplan.Mine{
		{ItemID: 1000, FacilityID: 2306, RatePerMinute: 5325},
		{ItemID: 1007, FacilityID: 2307, RatePerMinute: 1920},
		{ItemID: 1006, FacilityID: 2316, RatePerMinute: 5760, SpeedMultiplier: 1.5, FacilityMultiplier: 1},
		{ItemID: 1117, FacilityID: 2316, RatePerMinute: 450},
	}
	original := slices.Clone(mines)
	got := coalFirstMiningFallback(mines, 2)
	want := []industryplan.Mine{mines[2], mines[0], mines[1], mines[3]}
	if !slices.Equal(got, want) || !slices.Equal(mines, original) {
		t.Fatalf("reorder=%+v original=%+v", got, mines)
	}
	for _, failed := range []int{-1, 0, 1, 3, 4} {
		if got := coalFirstMiningFallback(mines, failed); got != nil {
			t.Fatalf("unexpected fallback for index %d", failed)
		}
	}
}
