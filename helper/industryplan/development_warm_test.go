package industryplan

import (
	"context"
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
)

func TestDevelopmentWarmHintGuardsDomainAndClonesRepair(t *testing.T) {
	contextWithHint, read := WithDevelopmentWarmHint(t.Context(), nil)
	raw := quant.Target{ItemID: 1112, RatePerMinute: 60}
	won := Result{CenterPlanetID: 101, Verified: true, Planets: []PlanetPlan{{PlanetID: 101}, {PlanetID: 104}},
		EnergyNeeds: []quant.ItemRate{{ItemID: 1803, RatePerMinute: 5}},
		expansionSeed: &assignment{moves: map[string]int64{"make": 104, "stale": 103},
			sourceLimits: map[resourceSite]float64{{104, kimberliteItemID}: 120}, powerMultipliers: map[int64]float64{104: 1.2},
			dryFactoryHosts: []int64{104, 103}},
	}
	trial := developmentRecipeTrial{Process: "kimberlite", Drops: []int64{102, 103}}
	rememberCompactDevelopment(contextWithHint, trial, won, false)
	hint := read()
	if hint == nil {
		t.Fatal("已验候选未留下复验提示")
	}
	won.expansionSeed.powerMultipliers[104] = 99
	req := Request{CenterPlanetID: 101, Quant: quant.Request{Targets: []quant.Target{raw}}}
	current := Result{CenterPlanetID: 101, Verified: true, Planets: []PlanetPlan{{PlanetID: 101}, {PlanetID: 104}, {PlanetID: 106}}}
	got, ok := hint.candidate(req, current, []developmentRecipeTrial{trial})
	if !ok || !slices.Equal(got.Drops, []int64{106}) || got.Policy.powerMultipliers[104] != 1.2 ||
		got.Policy.sourceLimits[resourceSite{104, kimberliteItemID}] != 120 || got.Policy.moves["make"] != 104 || got.Policy.moves["stale"] != 0 ||
		got.Policy.initialFuel[0].RatePerMinute != 5 || !slices.Equal(got.Policy.dryFactoryHosts, []int64{104}) {
		t.Fatalf("同工艺不同基准域的热提示不符：%+v %t", got, ok)
	}
	got.Policy.powerMultipliers[104] = 80
	if hint.power[104] != 1.2 {
		t.Fatal("本轮试排改写了已验提示")
	}
	if _, ok = hint.candidate(req, current, []developmentRecipeTrial{{Process: "organic"}}); ok {
		t.Fatal("当前允许工艺列表不存在仍试用")
	}
	req.StoragePlanetID = 106
	if _, ok = hint.candidate(req, current, []developmentRecipeTrial{trial}); ok {
		t.Fatal("热提示移走新基准的指定仓")
	}
	req.StoragePlanetID = 0
	current.Planets[1].PlanetID = 103
	if _, ok = hint.candidate(req, current, []developmentRecipeTrial{trial}); ok {
		t.Fatal("热提示越出新基准星域")
	}
	canceled, stop := context.WithCancel(t.Context())
	canceled, readCanceled := WithDevelopmentWarmHint(canceled, nil)
	stop()
	rememberCompactDevelopment(canceled, trial, won, false)
	if readCanceled() != nil {
		t.Fatal("取消仍发布了热提示")
	}
}

func TestDevelopmentWarmPlanStillRevalidatesCompact(t *testing.T) {
	req := Request{DevelopFully: true, CenterPlanetID: 101, Profile: "low", Preference: "construction",
		Quant: quant.Request{Dataset: "Vanilla", Targets: []quant.Target{{ItemID: 1112, RatePerMinute: 60}}},
	}
	price, err := quant.Solve(t.Context(), req.Quant)
	if err != nil {
		t.Fatal(err)
	}
	coal := recipeItemRate(price.RawInputs, coalItemID)
	if coal <= 0 {
		t.Fatal("预期普通金刚石以煤为原料")
	}
	world := World{SnapshotID: "warm-archive", RecipeUnlocked: func(int) bool { return true }, Planets: []Planet{
		{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true, Resources: []Resource{{ItemID: kimberliteItemID, Kind: "solid", Source: "saved", CapacityPerMinute: 360, UnitRatePerMinute: 60}, {ItemID: 1006, Kind: "solid", Source: "saved", CapacityPerMinute: .75 * coal, UnitRatePerMinute: .5 * coal}}},
		{ID: 102, StarID: 1, Buildable: true, ResourcesKnown: true, Position: [3]float64{10000}, Resources: []Resource{{ItemID: 1006, Kind: "solid", Source: "saved", CapacityPerMinute: .4 * coal, UnitRatePerMinute: .5 * coal}}},
	}}
	observed := 0
	validate := func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
		if usesExpansionKimberlite(Result{Plan: site.Plan}) {
			observed++
		}
		mined := map[int]float64{}
		for _, mine := range site.Mines {
			mined[mine.ItemID] += mine.RatePerMinute
		}
		return PlanetActual{Ports: site.Ports, ConnectedMining: mined, Power: site.Power}, nil
	}
	cold, read := WithDevelopmentWarmHint(t.Context(), nil)
	first, err := Plan(cold, req, world, validate, nil)
	hint := read()
	if err != nil || hint == nil || !first.Verified || first.Development == nil || first.Development.BaselinePlanets != 2 ||
		first.Development.FinalPlanets != 1 || !slices.Equal(first.AchievedTargets, req.Quant.Targets) || observed == 0 {
		t.Fatalf("普通双星→紧凑单星未达到，提示=%+v，已验=%t，工地=%v，尝试=%+v，错误=%v 状态=%s %v", hint, first.Verified, worksiteIDs(first), first.Development, err, first.Status, first.Warnings)
	}
	observed = 0
	hot, read := WithDevelopmentWarmHint(t.Context(), hint)
	next, err := Plan(hot, req, world, validate, nil)
	if err != nil || read() == nil || !next.Verified || next.Development.FinalPlanets != 1 || observed == 0 ||
		!slices.Equal(next.AchievedTargets, req.Quant.Targets) {
		t.Fatalf("热启动没有完成新的物理验证：%v %+v 验证次数=%d", err, next.Development, observed)
	}
}
