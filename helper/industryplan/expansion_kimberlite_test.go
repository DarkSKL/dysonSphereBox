package industryplan

import (
	"context"
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
)

func TestExpansionKimberliteFallbackRequiresBothOutcomes(t *testing.T) {
	request := Request{Preference: "construction", Quant: quant.Request{Dataset: "Vanilla", Targets: []quant.Target{{ItemID: 1112, RatePerMinute: 80}}}}
	world := World{RecipeUnlocked: func(int) bool { return true }, Planets: []Planet{
		{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true, Resources: []Resource{
			{ItemID: kimberliteItemID, Kind: "solid", Source: "saved", CapacityPerMinute: 240, UnitRatePerMinute: 60},
		}},
	}}
	prior := Result{Verified: true, Plan: quant.Result{Productions: []quant.Production{{RecipeID: kimberliteRecipeID}}}}
	ordinary := Result{Status: "layout_not_found"}
	var order []bool
	stall := Result{Status: "search_limited", LimitStage: "layout"}
	run := func(variant Request) (Result, error) {
		alternate := variant.Quant.Scheme.ItemRecipeChoices["金刚石"] != 0
		order = append(order, alternate)
		if alternate {
			return stall, nil
		}
		return ordinary, nil
	}
	got, _, err := expansionLayoutTrial(t.Context(), request, world, prior, 1.02, nil, run)
	if err != nil || !slices.Equal(order, []bool{true, false}) || expansionCanSetUpper(got) || got.LimitStage != stall.LimitStage {
		t.Fatalf("替代分支未决被误算成失败上界：%+v,%v,%v", got, order, err)
	}
	order = nil
	ordinary = Result{Status: "ready", Verified: true}
	got, _, err = expansionLayoutTrial(t.Context(), request, world, prior, 1.02, nil, run)
	if err != nil || !slices.Equal(order, []bool{true, false}) || !got.Verified {
		t.Fatalf("替代分支妨碍了原工艺后备：%+v,%v,%v", got, order, err)
	}
	order = nil
	ordinary = Result{Status: "infeasible"}
	stall = Result{Status: "layout_not_found"}
	got, _, err = expansionLayoutTrial(t.Context(), request, world, prior, 1.02, nil, run)
	if err != nil || !slices.Equal(order, []bool{true, false}) || !expansionCanSetUpper(got) {
		t.Fatalf("两种工艺已完成的失败未形成区间上端：%+v,%v,%v", got, order, err)
	}
	order = nil
	world.Planets[0].Resources[0].CapacityPerMinute = 1
	got, _, err = expansionLayoutTrial(t.Context(), request, world, prior, 1.02, nil, run)
	if err != nil || !slices.Equal(order, []bool{false}) || expansionCanSetUpper(got) {
		t.Fatalf("上档既用金伯利，矿量未查够不能封上端：%+v,%v,%v", got, order, err)
	}
	world.Planets[0].Resources[0].CapacityPerMinute = 240
	request.Quant.Scheme.ItemRecipeChoices = map[string]int{"金刚石": 1}
	if _, ok, err := expansionKimberliteRequest(t.Context(), request, world, nil); ok || err != nil {
		t.Fatal("显式配方不应被替换", ok, err)
	}
	request.Quant.Scheme.ItemRecipeChoices = nil
	world.RecipeUnlocked = func(int) bool { return false }
	if _, ok, err := expansionKimberliteRequest(t.Context(), request, world, nil); ok || err != nil {
		t.Fatal("未解锁配方不应被使用", ok, err)
	}
}

// TestExpansionKimberliteOpeningUsesRealNonCoalHeadroom 验证首跳不把地质总储量误作已接产能。
func TestExpansionKimberliteOpeningUsesRealNonCoalHeadroom(t *testing.T) {
	req := Request{Preference: "construction", Mining: MiningSettings{FacilityID: 2316, MaximizeOutput: true},
		Quant: quant.Request{Dataset: "Vanilla", Targets: []quant.Target{{ItemID: 1112, RatePerMinute: 60}}}}
	world := World{RecipeUnlocked: func(int) bool { return true }, Planets: []Planet{
		{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true, Resources: []Resource{
			{ItemID: kimberliteItemID, Kind: "solid", Source: "saved", CapacityPerMinute: 200, UnitRatePerMinute: 100},
		}},
		{ID: 102, StarID: 1, Buildable: true, ResourcesKnown: true},
	}}
	prior := Result{Verified: true, Planets: []PlanetPlan{
		{PlanetID: 101, Mines: []Mine{{ItemID: coalItemID, Kind: "solid", RatePerMinute: 120}}},
		{PlanetID: 102, Mines: []Mine{{ItemID: 1001, Kind: "solid", RatePerMinute: 100}}},
	}, Actuals: map[int64]PlanetActual{
		101: {ConnectedMining: map[int]float64{coalItemID: 121}},
		102: {ConnectedMining: map[int]float64{1001: 105}},
	}}
	got, err := expansionKimberliteOpening(t.Context(), req, world, prior, expansionInitialJump, nil)
	if err != nil || got != 1+3*expansionInitialStep {
		t.Fatalf("首跳必须受已接铁限制：%v %v", got, err)
	}
	prior.Actuals[102].ConnectedMining[1001] = 101
	got, err = expansionKimberliteOpening(t.Context(), req, world, prior, expansionInitialJump, nil)
	if err != nil || got != 0 {
		t.Fatalf("其它固矿余量不足时保留原入口：%v %v", got, err)
	}
}

// TestExpansionKimberliteCoalBridgeRequiresMeasuredInterval 防止把较宽候选或未查能力写成任何可行界。
func TestExpansionKimberliteCoalBridgeRequiresMeasuredInterval(t *testing.T) {
	best := Result{Verified: true, Plan: quant.Result{Productions: []quant.Production{{RecipeID: kimberliteRecipeID}}},
		Planets: []PlanetPlan{{PlanetID: 101, Mines: []Mine{{ItemID: coalItemID, Kind: "solid", RatePerMinute: 100}}}},
		Actuals: map[int64]PlanetActual{101: {ConnectedMining: map[int]float64{coalItemID: 101}}}}
	evidence := newExpansionCoalEvidence()
	ctx := context.WithValue(t.Context(), expansionCoalKey{}, evidence)
	evidence.checked[101], evidence.scouted[101], evidence.scouted[102] = 115, 114, 1000
	if got := expansionKimberliteCoalBridge(ctx, best, 1.25, 1.5); got != 1.375 {
		t.Fatalf("应先试中点而非叠加不同口径或域外矿源：%g", got)
	}
	for _, supply := range []float64{108, 126} {
		evidence.checked[101], evidence.scouted[101] = supply, supply
		if got := expansionKimberliteCoalBridge(ctx, best, 1.25, 1.5); got != 0 {
			t.Fatalf("已查煤率 %g 不落在桥档与远档之间：%g", supply, got)
		}
	}
}
