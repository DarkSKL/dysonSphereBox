package industryplan

import (
	"context"
	"math"
	"strings"
	"testing"

	"DysonSphereBox/helper/quant"
)

func cmPhotonDataset(extra ...quant.Recipe) *quant.Dataset {
	items := []quant.Item{
		{ID: criticalPhotonID, Name: "光子"},
		{ID: 41, Name: "中间品"}, {ID: 42, Name: "交付"}, {ID: 43, Name: "联产物"}, {ID: 44, Name: "矿石"},
	}
	d := &quant.Dataset{Items: items, ByID: map[int]quant.Item{}, Choices: map[string][]int{}, ExternalOnly: map[string]bool{"光子": true, "矿石": true}}
	for _, item := range items {
		d.ByID[item.ID] = item
	}
	d.Recipes = append([]quant.Recipe{
		{Factories: []int{2310}, Items: []int{criticalPhotonID}, ItemCounts: []float64{2}, Results: []int{41}, ResultCounts: []float64{2}},
		{Factories: []int{2901}, Items: []int{41}, ItemCounts: []float64{1}, Results: []int{42}, ResultCounts: []float64{1}},
	}, extra...)
	for i, recipe := range d.Recipes {
		for _, id := range recipe.Results {
			name := d.ByID[id].Name
			d.Choices[name] = append(d.Choices[name], i)
		}
	}
	return d
}

func TestCMPhotonProofKeepsPotentialSources(t *testing.T) {
	req := quant.Request{Targets: []quant.Target{{ItemID: 42, RatePerMinute: 120}}}
	if got := photonTargetFloor(req, cmPhotonDataset()); got != 15 {
		t.Fatalf("两级配方保守界为 15，得到 %g", got)
	}
	for _, test := range []struct {
		name    string
		setting quant.Settings
		recipes []quant.Recipe
	}{
		{name: "明示外供中间品", setting: quant.Settings{MineralizeList: map[string]bool{"中间品": true}}},
		{name: "明示外供目标", setting: quant.Settings{MineralizeList: map[string]bool{"交付": true}}},
		{name: "直接采集", setting: quant.Settings{DirectResourceItemIDs: []int{41}}},
		{name: "既有产线", setting: quant.Settings{NaturalProductionLine: []quant.NaturalProduction{{TargetItem: "中间品", MachineCount: 1}}}},
		{name: "额外倍率使保守界落入容差", setting: quant.Settings{IncRate: 1e9}},
		{name: "可行替代", recipes: []quant.Recipe{{Factories: []int{2310}, Items: []int{44}, ItemCounts: []float64{1}, Results: []int{41}, ResultCounts: []float64{1}}}},
		{name: "其余工序联产", recipes: []quant.Recipe{{Factories: []int{2310}, Items: []int{44}, ItemCounts: []float64{1}, Results: []int{43, 41}, ResultCounts: []float64{1, 1}}}},
		{name: "可预充后净自持", recipes: []quant.Recipe{{Factories: []int{2310}, Items: []int{41, 44}, ItemCounts: []float64{1, 1}, Results: []int{41, 43}, ResultCounts: []float64{2, 1}}}},
		{name: "不可建造设备允许外供", recipes: []quant.Recipe{{Factories: []int{2310, 1}, Items: []int{criticalPhotonID}, ItemCounts: []float64{1}, Results: []int{41}, ResultCounts: []float64{1}}}},
		{name: "数据集允许生产光子", recipes: []quant.Recipe{{Factories: []int{2310}, Items: []int{44}, ItemCounts: []float64{1}, Results: []int{criticalPhotonID}, ResultCounts: []float64{1}}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			probe := req
			probe.Settings = test.setting
			if got := photonTargetFloor(probe, cmPhotonDataset(test.recipes...)); got != 0 {
				t.Fatalf("上游仍有可能的无光子路径，不得给出正下界 %g", got)
			}
		})
	}
}

func TestCMVanillaWhitePhotonProof(t *testing.T) {
	zero := 0.
	request := Request{
		EnablePower: true, EnableFuel: true, Energy: EnergySettings{Default: EnergyChoice{Mode: "auto"}},
		Dyson: DysonSettings{Mode: "external", ExternalPhotonLimitPerMinute: &zero},
		Quant: quant.Request{Dataset: "Vanilla", Targets: []quant.Target{{ItemID: 6006, RatePerMinute: 2000}}},
	}
	base, err := quant.Solve(t.Context(), request.Quant)
	if err != nil {
		t.Fatal(err)
	}
	if !provenZeroPhotonDeficit(request, base) {
		t.Fatal("原版白矩阵的强依赖链应能证明零光子不可行")
	}
	request.Quant.Settings.MineralizeList = map[string]bool{"反物质": true}
	if provenZeroPhotonDeficit(request, base) {
		t.Fatal("显式外供高阶原料时，历史方案的正光子需求不能当作证明")
	}
	request.Quant.Settings.MineralizeList = nil
	positive := .01
	for _, limit := range []*float64{nil, &positive} {
		request.Dyson.ExternalPhotonLimitPerMinute = limit
		if provenZeroPhotonDeficit(request, base) {
			t.Fatal("未填或非零限额应保持原路径")
		}
	}
	request.Dyson = DysonSettings{Mode: "sphere", ExternalPhotonLimitPerMinute: &zero}
	if provenZeroPhotonDeficit(request, base) {
		t.Fatal("自供模式不应用玩家外供的零限制")
	}
}

func TestCMStopsOnSettledMultiPlanetLedger(t *testing.T) {
	zero := 0.
	world := World{Planets: []Planet{
		{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true, WindFactor: .25},
		{ID: 102, StarID: 1, Buildable: true, ResourcesKnown: true, WindFactor: .25, Position: [3]float64{20000}},
		{ID: 201, StarID: 2, Buildable: true, ResourcesKnown: true, WindFactor: .25, Position: [3]float64{80000}},
	}}
	request := Request{
		EnablePower: true, EnableFuel: true,
		Energy:          EnergySettings{Default: EnergyChoice{Mode: "auto"}, AllowedFacilityIDs: []int{2203}},
		Dyson:           DysonSettings{Mode: "external", ExternalPhotonLimitPerMinute: &zero},
		TargetPlanetIDs: []int64{101, 102},
		Quant: quant.Request{Targets: []quant.Target{
			{ItemID: 1122, RatePerMinute: 5}, {ItemID: 1122, RatePerMinute: 7},
		}},
	}
	result, err := Plan(t.Context(), request, world, func(_ context.Context, _ PlanetPlan) (PlanetActual, error) {
		t.Error("已闭合的超额候选不得进入施工")
		return PlanetActual{}, nil
	}, nil)
	if err != nil || !closedZeroPhotonRejection(result) || result.Candidates != 1 {
		t.Fatalf("首个已闭合候选应停止枚举：状态=%s，候选=%d，光子=%+v，错误=%v", result.Status, result.Candidates, result.ExternalPhotonSupply, err)
	}
	if math.Abs(result.ExternalPhotonSupply.RequiredPerMinute-12) > 1e-8 {
		t.Fatalf("保留的是完整候选账而非下界：%+v", result.ExternalPhotonSupply)
	}
	if !strings.Contains(strings.Join(result.Warnings, " "), "本候选已结算") {
		t.Fatal("缺少报告账目来源说明")
	}
}
