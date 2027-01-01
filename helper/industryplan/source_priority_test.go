package industryplan

import (
	"context"
	"maps"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestTightestSolidUsesCapacityBeforeLocalBias 检查备选只优先相对库存吃紧的固矿，不把外供或水当成候选。
func TestTightestSolidUsesCapacityBeforeLocalBias(t *testing.T) {
	const coal = 1006
	req := Request{Mining: MiningSettings{FacilityID: 2316, MaximizeOutput: true, SpeedMultiplier: 1.5, FacilityMultiplier: 1}}
	base := quant.Result{MachineCount: 20000, RawInputs: []quant.ItemRate{
		{ItemID: coal, RatePerMinute: 2000},
		{ItemID: 1005, RatePerMinute: 5000},
		{ItemID: 1000, RatePerMinute: 50000},
	}, ExternalInputItemIDs: []int{1005}}
	ids := []int64{101, 102}
	a := Planet{ID: 101, Buildable: true, ResourcesKnown: true, Resources: []Resource{
		{ItemID: coal, Kind: "solid", Count: 5}, {ItemID: 1005, Kind: "solid", Count: 50}, {ItemID: 1000, Kind: "liquid", UnitRatePerMinute: 50},
	}}
	b := Planet{ID: 102, Buildable: true, ResourcesKnown: true, Resources: []Resource{{ItemID: coal, Kind: "solid", Count: 30}}}
	priority := tightestSolidInput(req, base, map[int64]Planet{101: a, 102: b}, ids)
	if priority != coal {
		t.Fatalf("最紧的固矿取错了：%d", priority)
	}
	c := candidate{req: req, ids: ids, world: map[int64]*location{101: {planet: a}, 102: {planet: b}}}
	if want := c.miningOrder(c.world[101], coal, 200, nil)[0]; want != 101 {
		t.Fatal("正常候选仍应先用本地矿")
	}
	c.prioritySolid = priority
	if got := c.miningOrder(c.world[101], coal, 200, nil)[0]; got != 102 {
		t.Fatalf("本地小矿不应先占稀紧矿种的合同：%d", got)
	}
}

// TestScoutPrefersConnectedCoalNotNominal 验证首选按出带收据而不是矿点数量分工，不改常规后备。
func TestScoutPrefersConnectedCoalNotNominal(t *testing.T) {
	const coal = 1006
	req := Request{Mining: MiningSettings{FacilityID: 2316}}
	base := quant.Result{RawInputs: []quant.ItemRate{{ItemID: coal, RatePerMinute: 200}}}
	nominal := []Resource{{ItemID: coal, Kind: "solid", CapacityPerMinute: 500, UnitRatePerMinute: 100}}
	planets := map[int64]Planet{
		1: {ID: 1, Buildable: true, ResourcesKnown: true, Resources: nominal},
		2: {ID: 2, Buildable: true, Resources: []Resource{{ItemID: coal, Kind: "solid"}}},
	}
	world := World{
		CheckSourceSites: func(_ context.Context, p PlanetPlan) error {
			if len(p.Mines) != 1 || p.Mines[0].ItemID != coal || len(p.Ports) != 1 || p.Ports[0].Kind != "export" {
				t.Errorf("预检未验证真实出带合同：%+v", p)
			}
			if p.PlanetID == 1 {
				return &SourcePlacementError{ItemID: coal, AvailableRatePerMinute: 30, Description: "只接出 30"}
			}
			return nil
		},
		ResolveResources: func(_ context.Context, id int64) ([]Resource, bool, error) {
			if id != 2 {
				t.Errorf("已查星不应再精算：%d", id)
			}
			return nominal, true, nil
		},
	}
	original := assignment{center: 1, prioritySolid: coal}
	got, inspected := scoutPrioritySource(t.Context(), req, world, base, planets, []int64{1, 2}, original, coal, "solid", func(Progress) {})
	if inspected != 1 || got.surveyedMining[coal][1] != 30 || got.sourceLimits[resourceSite{1, coal}] != 30 ||
		got.surveyedMining[coal][2] != 500 || len(original.sourceLimits) != 0 {
		t.Fatalf("没有按实接额度补勘并保留普通候选：%d, %+v", inspected, got)
	}

	// 同一快照的地质命中仍须进入下轮接带预检，但不计作物理精算。
	planets[2] = Planet{ID: 2, Buildable: true, Resources: []Resource{{ItemID: coal, Kind: "solid"}}}
	world.CachedResources = func(id int64) ([]Resource, bool, bool) {
		return nominal, id == 2, id == 2
	}
	world.ResolveResources = func(_ context.Context, id int64) ([]Resource, bool, error) {
		t.Errorf("缓存星不应再精算：%d", id)
		return nil, false, nil
	}
	warm, inspected := scoutPrioritySource(t.Context(), req, world, base, planets, []int64{1, 2}, original, coal, "solid", func(Progress) {})
	if inspected != 0 || !maps.Equal(warm.surveyedMining[coal], got.surveyedMining[coal]) || !maps.Equal(warm.sourceLimits, got.sourceLimits) {
		t.Fatalf("冷热勘察结果不同或重复精算：精算 %d，冷热接带 %v / %v", inspected, got.surveyedMining, warm.surveyedMining)
	}
}

// TestScoutPumpsKeepUnprobedHeadroom 水泵可达到试摆数时，只优先这段流量并保留之后增放的可能。
func TestScoutPumpsKeepUnprobedHeadroom(t *testing.T) {
	const water = 1000
	req := Request{Mining: MiningSettings{FacilityID: 2316, SpeedMultiplier: 1.5}}
	base := quant.Result{RawInputs: []quant.ItemRate{{ItemID: water, RatePerMinute: 1400}}}
	planets := map[int64]Planet{}
	for id := int64(1); id <= 2; id++ {
		planets[id] = Planet{ID: id, Buildable: true, ResourcesKnown: true,
			Resources: []Resource{{ItemID: water, Kind: "liquid", UnitRatePerMinute: 50}}}
	}
	world := World{CheckSourceSites: func(_ context.Context, p PlanetPlan) error {
		if len(p.Mines) != 1 || p.Mines[0].FacilityID != 2306 || p.Mines[0].RatePerMinute != 1200 {
			t.Errorf("岸线探测超出十六台泵或错用设施：%+v", p.Mines)
		}
		return nil
	}}
	const coal = 1006
	original := assignment{center: 1, prioritySolid: coal, sourceLimits: map[resourceSite]float64{{1, coal}: 360}}
	got, _ := scoutPrioritySource(t.Context(), req, world, base, planets, []int64{1, 2}, original, water, "liquid", func(Progress) {})
	if len(got.sourceLimits) != 1 || got.sourceLimits[resourceSite{1, coal}] != 360 ||
		got.surveyedMining[water][1] != 1200 || got.surveyedMining[water][2] != 1200 {
		t.Fatalf("水已测速率不应覆盖上限或旧物料：%+v", got)
	}
}
