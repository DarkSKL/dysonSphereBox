package industryplan

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestRetainedFactorySearchReusesExactAssignment 核对一次扩产在同一合同上试不同选区，不用细分下标改派制造。
func TestRetainedFactorySearchReusesExactAssignment(t *testing.T) {
	disabled := false
	req := Request{Preference: "construction", CenterPlanetID: 101, EnableMining: &disabled, TargetPlanetIDs: []int64{101, 102},
		Quant: quant.Request{Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 3840}, {ItemID: 1101, RatePerMinute: 3840}}}}
	world := World{Planets: []Planet{
		{ID: 101, Buildable: true, StarID: 1, ResourcesKnown: true},
		{ID: 102, Buildable: true, StarID: 1, ResourcesKnown: true, Position: [3]float64{10000}},
	}}
	prior, err := Plan(t.Context(), req, world, func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
		return PlanetActual{Ports: site.Ports}, nil
	}, nil)
	if err != nil || !prior.Verified || len(prior.Planets) != 2 {
		t.Fatalf("前档未通过两星合同：%s %v", prior.Status, err)
	}
	req.Quant.Targets[0].RatePerMinute += 60
	var initial PlanetPlan
	var centered, full bool
	result, err := planOnce(t.Context(), req, world, func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
		if len(site.BlockIDs) == 0 || initial.PlanetID != 0 && site.PlanetID != initial.PlanetID {
			return PlanetActual{Ports: site.Ports}, nil
		}
		contract := site
		contract.CanRelocate, contract.CenterRegionsOnly, contract.DeferFactoryFallback, contract.RetryFactoryTemplates = false, false, false, false
		if initial.PlanetID == 0 {
			initial = contract
		} else if !reflect.DeepEqual(initial, contract) {
			t.Fatal("检测到另一份采矿、物流、制造或供电合同")
		}
		if centered && !site.CenterRegionsOnly {
			full = true
			return PlanetActual{Ports: site.Ports}, nil
		}
		centered = centered || site.CenterRegionsOnly
		return PlanetActual{}, &FactoryPlacementError{FirstUnplaced: 62, DeferredRegions: true, Err: errors.New("本纬区原版碰撞")}
	}, nil, &prior)
	if err != nil || !centered || !full || !result.Verified {
		t.Fatalf("保留工地未按原合同逐级完成：中心 %t，全区 %t，%s %v", centered, full, result.Status, err)
	}
}

// TestNextFactorySearchLeavesOtherCandidates 检查范围晋级不会改写共享的原后备，不会把普通碰撞或欠电当成待查纬区。
func TestNextFactorySearchLeavesOtherCandidates(t *testing.T) {
	old := assignment{retainedWorksites: true, fullSearch: map[int64]factorySearchDepth{1302: centerFactorySearch}}
	const bad = 6005
	err := errors.New("原版静态盒冲突")
	for _, miss := range []FactoryPlacementError{{Err: err}, {DeferredRegions: true, MinimumPowerMW: 20, Err: err}} {
		if _, ok := nextFactorySearch(old, bad, &miss, false); ok {
			t.Fatal("只有明确未查并且非欠电的布局可晋级")
		}
	}
	miss := &FactoryPlacementError{DeferredTemplates: true, DeferredRegions: true, Err: err}
	current := old
	for _, want := range []factorySearchDepth{retryQuickFactorySearch, centerFactorySearch, allFactoryRegions} {
		var ok bool
		current, ok = nextFactorySearch(current, bad, miss, false)
		if !ok || current.fullSearch[bad] != want || current.fullSearch[1302] != centerFactorySearch || old.fullSearch[bad] != quickFactorySearch {
			t.Fatalf("档位或其他候选被改写，预期档位 %d：%v / %v", want, old.fullSearch, current.fullSearch)
		}
	}
	if _, ok := nextFactorySearch(current, bad, miss, false); ok {
		t.Fatal("全纬区之后仍重复施工")
	}
}

// TestQueueRetainedFullSearchExact 身份必须包含真实矿源和选区。静态制造模板相同不是同合同。
func TestQueueRetainedFullSearchExact(t *testing.T) {
	const bad = 6005
	policy := assignment{retainedWorksites: true, verifyFirst: bad, fullSearch: map[int64]factorySearchDepth{bad: allFactoryRegions}}
	makeCandidate := func(rate float64) evaluated {
		return evaluated{policy: policy, result: Result{Planets: []PlanetPlan{{PlanetID: bad, Mines: []Mine{{ItemID: 1006, RatePerMinute: rate}}}}}}
	}
	queue := queueRetainedFullSearch(nil, makeCandidate(4320))
	queue = queueRetainedFullSearch(queue, makeCandidate(4320))
	queue = queueRetainedFullSearch(queue, makeCandidate(5400))
	if len(queue) != 2 || queue[0].result.Planets[0].Mines[0].RatePerMinute != 4320 || queue[1].result.Planets[0].Mines[0].RatePerMinute != 5400 {
		t.Fatalf("收敛候选丢失不同矿量，或同合同重复：%+v", queue)
	}
}
