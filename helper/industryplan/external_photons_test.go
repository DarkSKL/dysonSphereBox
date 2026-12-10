package industryplan

// 文件职责：核对光子外供的全线守恒和自动电源选择；使用：原版量化规划回归；边界：星球风况是合成输入，施工导出由服务测试覆盖。

import (
	"math"
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestExternalPhotonPowerFallback 职责：确认超额自动电源可以替换；使用：完整量化和能源闭合入口；边界：玩家锁定反物质电源时必须显示真实缺口。
func TestExternalPhotonPowerFallback(t *testing.T) {
	world := World{Planets: []Planet{{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true, WindFactor: .25}}}
	request := Request{
		EnablePower: true, EnableFuel: true,
		Energy: EnergySettings{Default: EnergyChoice{Mode: "auto"}, AllowedFacilityIDs: []int{2210, 2203}},
		Dyson:  DysonSettings{Mode: "external"},
		Quant: quant.Request{Targets: []quant.Target{{ItemID: 1122, RatePerMinute: 1.25}}, Settings: quant.Settings{
			MineralizeList: map[string]bool{"临界光子": true, "湮灭约束球": true, "钛合金": true},
		}},
	}
	regular, err := Plan(t.Context(), request, world, nil, nil)
	if err != nil || len(regular.Planets) != 1 || regular.Planets[0].Power == nil || regular.Planets[0].Power.FacilityID != 2210 || regular.ExternalPhotonSupply == nil || regular.ExternalPhotonSupply.RequiredPerMinute <= 1.25 {
		t.Fatalf("无上限时应按常规偏好选择反物质电源：%+v %v", regular, err)
	}
	limit := 1.25
	request.Dyson.ExternalPhotonLimitPerMinute = &limit
	alternative, err := Plan(t.Context(), request, world, nil, nil)
	if err != nil || alternative.Status != "conditional" || len(alternative.Planets) != 1 || alternative.Planets[0].Power == nil || alternative.Planets[0].Power.FacilityID != 2203 {
		t.Fatalf("达到外供上限时应改选风电：%+v %v", alternative, err)
	}
	if s := alternative.ExternalPhotonSupply; s == nil || s.RequiredPerMinute != limit || s.ShortfallPerMinute != 0 {
		t.Fatalf("替代电源的光子收支错误：%+v", s)
	}
	request.Energy.Default = EnergyChoice{Mode: "fixed", FacilityID: 2210}
	blocked, err := Plan(t.Context(), request, world, nil, nil)
	if err != nil || blocked.Status != "infeasible" || blocked.Verified {
		t.Fatalf("外供不足的固定电源应拒绝：%s %v %v", blocked.Status, blocked.Warnings, err)
	}
	if s := blocked.ExternalPhotonSupply; s == nil || math.Abs(s.RequiredPerMinute-4.85) > 1e-9 || math.Abs(s.ShortfallPerMinute-3.6) > 1e-9 {
		t.Fatalf("应合计配方 1.25 和电源 3.6：%+v", s)
	}
	request.EnableFuel = false
	externalFuel, err := Plan(t.Context(), request, world, nil, nil)
	if s := externalFuel.ExternalPhotonSupply; err != nil || externalFuel.Status != "conditional" || s == nil || s.RequiredPerMinute != limit || s.ShortfallPerMinute != 0 {
		t.Fatalf("玩家直接外供燃料棒时不应折算成额外光子：%+v %v", s, err)
	}
}

// TestExternalPhotonByproductScaleDown 职责：验证加工的额外光子超额时缩减或取消加工；使用：光子外供回归；边界：只核对量化，不施工。
func TestExternalPhotonByproductScaleDown(t *testing.T) {
	const capsule = 1608
	const target = 2000.
	mining := false
	world := World{Planets: []Planet{{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true}}}
	request := Request{
		EnableMining: &mining, ByproductProductIDs: []int{capsule}, AllowByproductSupplement: true,
		Dyson: DysonSettings{Mode: "external"},
		Quant: quant.Request{Dataset: "Vanilla", Targets: []quant.Target{{ItemID: 1122, RatePerMinute: target}}},
	}
	dataset, err := quant.LoadVanillaDataset(request.Quant.Dataset)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range dataset.Recipes {
		scheme := quant.RecipeScheme{}
		if r.Proliferator&2 != 0 {
			scheme.ProductionMode, scheme.IncreasePoints = 2, 4
		}
		request.Quant.Scheme.SchemeForRecipe = append(request.Quant.Scheme.SchemeForRecipe, scheme)
	}
	unlimited, err := quant.Solve(t.Context(), request.Quant.WithByproductProducts([]int{capsule}, false))
	maximum := byproductTargetRate(unlimited, capsule)
	if err != nil || maximum <= 0 || recipeItemRate(unlimited.RawInputs, criticalPhotonID) <= 2400 {
		t.Fatalf("满档胶囊应超额：%+v，%+v，%v", unlimited.ByproductTargets, unlimited.RawInputs, err)
	}
	for _, limit := range []float64{2400, target} {
		request.Dyson.ExternalPhotonLimitPerMinute = &limit
		result, err := Plan(t.Context(), request, world, nil, nil)
		want := 0.
		if limit > target {
			want = maximum / 2
		}
		got := byproductTargetRate(result.Plan, capsule)
		if err != nil || result.Status == "infeasible" || result.ExternalPhotonSupply == nil ||
			result.ExternalPhotonSupply.ShortfallPerMinute != 0 || math.Abs(got-want) > quant.FlowTolerance(got, want) ||
			!slices.Equal(result.Plan.Targets[:1], request.Quant.Targets) {
			t.Fatalf("上限 %.0f：主单应保持 %.0f，胶囊应从 %.6g 缩到 %.6g，实际 %.6g；状态 %s，光子 %+v，错误 %v",
				limit, target, maximum, want, got, result.Status, result.ExternalPhotonSupply, err)
		}
	}
}

// TestExternalPhotonNetFlow 职责：核对多星来料和辅助燃料的账目；使用：外供统计回归；边界：合成跨星调拨和直接供电凭证隔离统计规则。
func TestExternalPhotonNetFlow(t *testing.T) {
	limit := 6.25
	settings := DysonSettings{Mode: "external", ExternalPhotonLimitPerMinute: &limit}
	plan := quant.Result{
		RawInputs:            []quant.ItemRate{{ItemID: criticalPhotonID, RatePerMinute: 4.25}},
		ExternalInputItemIDs: []int{criticalPhotonID},
	}
	external := []External{
		{PlanetID: 101, ItemID: criticalPhotonID, Kind: "declared-input", RatePerMinute: 2},
		{PlanetID: 201, ItemID: criticalPhotonID, Kind: "declared-input", RatePerMinute: 2.25},
		{PlanetID: 101, PeerPlanetID: 201, ItemID: criticalPhotonID, Kind: "transport", RatePerMinute: 1},
		{PlanetID: 201, ItemID: criticalPhotonID, Kind: "fuel-input", RatePerMinute: 2},
		{PlanetID: 201, ItemID: 1803, Kind: "fuel-input", RatePerMinute: 50},
	}
	if s := externalPhotonSupply(settings, plan, external); s.RequiredPerMinute != limit || s.ShortfallPerMinute != 0 {
		t.Fatalf("只应累计实际净来料与直接外供的光子燃料：%+v", s)
	}
}

// TestExternalPhotonInvalidLimit 职责：验证只有有效非负数可声明为上限；使用：直接规划入口；边界：保留非外供模式的请求兼容。
func TestExternalPhotonInvalidLimit(t *testing.T) {
	world := World{Planets: []Planet{{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true}}}
	request := Request{Quant: quant.Request{Targets: []quant.Target{{ItemID: criticalPhotonID, RatePerMinute: 1}}}, Dyson: DysonSettings{Mode: "external"}}
	for _, limit := range []float64{-1, math.Inf(1), math.NaN()} {
		request.Dyson.ExternalPhotonLimitPerMinute = &limit
		if _, err := Plan(t.Context(), request, world, nil, nil); err == nil {
			t.Fatalf("接受了无效上限 %v", limit)
		}
	}
	request.Dyson.Mode = "unconfigured"
	if result, err := Plan(t.Context(), request, world, nil, nil); err != nil || result.Status != "missing_data" || result.ExternalPhotonSupply != nil {
		t.Fatalf("未配置模式应沿用既有光子条件：%s %v", result.Status, err)
	}
}
