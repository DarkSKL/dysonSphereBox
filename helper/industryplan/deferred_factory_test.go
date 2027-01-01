package industryplan

import (
	"context"
	"errors"
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestDeferredTemplatesRestoreOriginalSearch 验证后缀无法迁移时按原分工、原可迁搜索档重新验收两处交付。
func TestDeferredTemplatesRestoreOriginalSearch(t *testing.T) {
	mining := false
	req := Request{CenterPlanetID: 101, EnableMining: &mining, TargetPlanetIDs: []int64{101, 102},
		Quant: quant.Request{Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 3840}, {ItemID: 1101, RatePerMinute: 3840}}}}
	world := World{Planets: []Planet{
		{ID: 101, Buildable: true, StarID: 1, ResourcesKnown: true},
		{ID: 102, Buildable: true, StarID: 1, ResourcesKnown: true, Position: [3]float64{10000}},
	}}
	var origin int64
	var blocks []string
	var triedMove, restored bool
	result, err := Plan(t.Context(), req, world, func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
		if len(site.BlockIDs) == 0 {
			return PlanetActual{Ports: site.Ports}, nil
		}
		if origin == 0 {
			if !site.DeferFactoryFallback || len(site.BlockIDs) < 2 {
				t.Fatalf("未进入多星分工初筛 %+v", site)
			}
			origin, blocks = site.PlanetID, slices.Clone(site.BlockIDs)
			return PlanetActual{}, &FactoryPlacementError{FirstUnplaced: 1, DeferredTemplates: true, Err: errors.New("原工序的尾部尚未放下")}
		}
		if site.PlanetID != origin || !slices.Equal(blocks, site.BlockIDs) {
			triedMove = true
			return PlanetActual{}, &FactoryPlacementError{FirstUnplaced: -1, Err: errors.New("替代分工放不下")}
		}
		if !triedMove || site.DeferFactoryFallback || !site.RetryFactoryTemplates || !site.CanRelocate || site.CenterRegionsOnly {
			t.Fatalf("原合同复查的时序或选区错误，可迁 %t，推迟 %t，中心 %t", site.CanRelocate, site.DeferFactoryFallback, site.CenterRegionsOnly)
		}
		restored = true
		return PlanetActual{Ports: site.Ports}, nil
	}, nil)
	if err != nil || !restored || !result.Verified || len(result.Planets) != 2 {
		t.Fatalf("原工区的完整复查没有交付，恢复 %t，状态 %s，错误 %v", restored, result.Status, err)
	}
}
