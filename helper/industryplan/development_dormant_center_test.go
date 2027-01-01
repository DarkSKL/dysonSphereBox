package industryplan

// 文件职责：核对空闲中心与固定交付并存时，充分开发仍能在已有工地完成替代工艺。
// 使用：通过公开 Plan 入口对比普通工包、锁定替代工艺的对照工包与充分开发工包。
// 边界：逐星验证器提供可控的容量回执，不代替实档落位或蓝图 ZIP 验收。

import (
	"context"
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestDevelopmentConsolidatesWithDormantCenter 核对未承担施工职责的指定中心不阻断已有工地缩域，且成品不移交到中心。
func TestDevelopmentConsolidatesWithDormantCenter(t *testing.T) {
	const receiver, coalSite, center = 101, 102, 103
	req := Request{CenterPlanetID: center, TargetPlanetIDs: []int64{receiver}, Profile: "low", Preference: "construction",
		Quant: quant.Request{Dataset: "Vanilla", Targets: []quant.Target{{ItemID: expansionDiamondID, RatePerMinute: 60}}},
	}
	price, err := quant.Solve(t.Context(), req.Quant)
	if err != nil {
		t.Fatal(err)
	}
	coal := recipeItemRate(price.RawInputs, coalItemID)
	if coal <= 0 {
		t.Fatal("普通工艺必须需要煤矿才能验证换工艺的价值")
	}
	world := World{SnapshotID: "dormant-center", RecipeUnlocked: func(int) bool { return true }, Planets: []Planet{
		{ID: receiver, StarID: 1, Buildable: true, ResourcesKnown: true, Resources: []Resource{
			{ItemID: kimberliteItemID, Kind: "solid", Source: "saved", CapacityPerMinute: 360, UnitRatePerMinute: 60},
			{ItemID: coalItemID, Kind: "solid", Source: "saved", CapacityPerMinute: .75 * coal, UnitRatePerMinute: .5 * coal},
		}},
		{ID: coalSite, StarID: 1, Buildable: true, ResourcesKnown: true, Position: [3]float64{10000}, Resources: []Resource{
			{ItemID: coalItemID, Kind: "solid", Source: "saved", CapacityPerMinute: .4 * coal, UnitRatePerMinute: .5 * coal},
		}},
		{ID: center, StarID: 1, Buildable: true, ResourcesKnown: true, Position: [3]float64{1000}},
	}}
	validated := []int64{}
	validate := func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
		if usesExpansionKimberlite(Result{Plan: site.Plan}) {
			validated = append(validated, site.PlanetID)
		}
		mined := map[int]float64{}
		for _, mine := range site.Mines {
			mined[mine.ItemID] += mine.RatePerMinute
		}
		return PlanetActual{Ports: site.Ports, ConnectedMining: mined, Power: site.Power}, nil
	}
	ordinary, err := Plan(t.Context(), req, world, validate, nil)
	if err != nil || !ordinary.Verified || ordinary.CenterPlanetID != center || !slices.Equal(worksiteIDs(ordinary), []int64{receiver, coalSite}) {
		t.Fatalf("普通工包应为双星且不施工于指定中心，工地 %v，状态 %s，错误 %v，警告 %v", worksiteIDs(ordinary), ordinary.Status, err, ordinary.Warnings)
	}
	data, err := quant.LoadVanillaDataset(req.Quant.Dataset)
	if err != nil {
		t.Fatal(err)
	}
	name := data.ByID[expansionDiamondID].Name
	locked := req
	locked.Quant.Scheme.ItemRecipeChoices = map[string]int{name: developmentRecipeIndex(data, name, kimberliteRecipeID)}
	single, err := Plan(t.Context(), locked, world, validate, nil)
	if err != nil || !single.Verified || single.CenterPlanetID != center || !slices.Equal(worksiteIDs(single), []int64{receiver}) ||
		!usesExpansionKimberlite(single) || !slices.Equal(validated, []int64{receiver}) {
		t.Fatalf("可施工对照应在原交付星用金伯利矿完成，工地 %v，实际核验星 %v，状态 %s，错误 %v，警告 %v", worksiteIDs(single), validated, single.Status, err, single.Warnings)
	}
	validated = nil
	req.DevelopFully = true
	developed, err := Plan(t.Context(), req, world, validate, nil)
	if err != nil || !developed.Verified || developed.Development == nil || !developed.Development.Completed ||
		developed.CenterPlanetID != center || !slices.Equal(worksiteIDs(developed), []int64{receiver}) || !usesExpansionKimberlite(developed) ||
		!slices.Equal(validated, []int64{receiver}) || !slices.Equal(developed.AchievedTargets, req.Quant.Targets) {
		t.Fatalf("充分开发应保留空闲中心且把金刚石工包由两星减为一星，工地 %v，实际复验星 %v，发展回执 %+v，状态 %s，错误 %v",
			worksiteIDs(developed), validated, developed.Development, developed.Status, err)
	}
	if !slices.ContainsFunc(developed.Actuals[receiver].Ports, func(p Port) bool {
		return p.ItemID == expansionDiamondID && p.Kind == "delivery" && p.RatePerMinute == 60
	}) {
		t.Fatal("实际回执须保留原指定交付星的金刚石 60/min")
	}
}
