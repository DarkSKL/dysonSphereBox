package industryplan

import (
	"context"
	"math"
	"slices"
	"strings"
	"testing"

	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/quant"
)

// TestFactoryEquipmentCacheMatchesDirect 对比真实大小制造块的辅机计数，含重复取用及施工档位变化。
func TestFactoryEquipmentCacheMatchesDirect(t *testing.T) {
	ctx := context.Background()
	plan, err := quant.Solve(ctx, quant.Request{Dataset: "Vanilla", Targets: []quant.Target{{ItemID: 6006, RatePerMinute: 2000}}})
	if err != nil {
		t.Fatal(err)
	}
	plan, err = splitFactoryProductions(ctx, plan, true)
	if err != nil {
		t.Fatal(err)
	}
	data, err := quant.LoadDataset(plan.Dataset)
	if err != nil {
		t.Fatal(err)
	}
	cache := newFactoryEquipmentCache()
	for _, level := range []int{1, 3, 1} {
		arms, coaters := cache.accessories(data, plan.Productions, level, level)
		wantArms, wantCoaters := buildcore.EstimateFactoryAccessories(data, plan.Productions, level, level)
		if arms != wantArms || coaters != wantCoaters {
			t.Fatalf("档位 %d 的辅机估算：得到 %d/%d，原值 %d/%d", level, arms, coaters, wantArms, wantCoaters)
		}
	}
}

// TestEnergyRejectedSiteDoesNotEstimateLaterFactory 保留原电源失败条件，只跳过该候选肯定不会用到的后续估算。
func TestEnergyRejectedSiteDoesNotEstimateLaterFactory(t *testing.T) {
	order := quant.Request{Dataset: "Vanilla", Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 60}}}
	plan, err := quant.Solve(t.Context(), order)
	if err != nil {
		t.Fatal(err)
	}
	cache := newFactoryEquipmentCache()
	ctx := context.WithValue(t.Context(), factoryEquipmentKey{}, cache)
	c := candidate{
		ctx: ctx,
		req: Request{Quant: order, EnablePower: true, ConstructionBeltLevel: 1, ConstructionInserterLevel: 1,
			Energy: EnergySettings{Default: EnergyChoice{Mode: "auto"}, AllowedFacilityIDs: []int{2203}}},
		ids: []int64{101, 102},
		world: map[int64]*location{
			101: {planet: Planet{ID: 101, StarID: 1, Buildable: true, WindFactor: 1}, plan: PlanetPlan{OutboundVesselMW: 3000}},
			102: {planet: Planet{ID: 102, StarID: 1, Buildable: true, WindFactor: 1}, plan: PlanetPlan{Plan: plan}},
		},
	}
	if err := c.planEnergy(); err == nil || !strings.Contains(err.Error(), "固定选址格网") || cache.cardinality != 0 {
		t.Fatalf("前序电源硬约束必须维持，失败后没有用到后续厂的估算：%v，已估 %d", err, cache.cardinality)
	}
	c.world[101].plan.OutboundVesselMW = 30
	if err := c.planEnergy(); err != nil || cache.cardinality == 0 || c.world[102].plan.Power == nil {
		t.Fatalf("前序能供电时必须给后续厂正常估算并供电：%v，已估 %d", err, cache.cardinality)
	}
}

// TestFactoryEquipmentCacheReusesEqualFuelRows 用大订单重建容量指针并复核同值批次。实际流量有差异的同行仍须重新估算。
func TestFactoryEquipmentCacheReusesEqualFuelRows(t *testing.T) {
	plan, err := quant.Solve(t.Context(), quant.Request{Dataset: "Vanilla", Targets: []quant.Target{{ItemID: 6006, RatePerMinute: 10000}}})
	if err != nil {
		t.Fatal(err)
	}
	plan, err = splitFactoryProductions(t.Context(), plan, true)
	if err != nil {
		t.Fatal(err)
	}
	data, err := quant.LoadDataset(plan.Dataset)
	if err != nil {
		t.Fatal(err)
	}
	c := newFactoryEquipmentCache()
	wantArms, wantCoaters := buildcore.EstimateFactoryAccessories(data, plan.Productions, 1, 1)
	if arms, coaters := c.accessories(data, plan.Productions, 1, 1); arms != wantArms || coaters != wantCoaters {
		t.Fatalf("初次估算的辅机数变了：%d/%d 与 %d/%d", arms, coaters, wantArms, wantCoaters)
	}
	first := c.cardinality
	if first <= 0 || first >= len(plan.Productions) {
		t.Fatalf("真实大单未复用同值切块：%d 种，共 %d 行", first, len(plan.Productions))
	}
	cloned := slices.Clone(plan.Productions)
	for i := range cloned {
		capacity := *cloned[i].Capacity
		cloned[i].Capacity = &capacity
	}
	if arms, coaters := c.accessories(data, cloned, 1, 1); arms != wantArms || coaters != wantCoaters || c.cardinality != first {
		t.Fatalf("重算后值相同的块应沿用准确辅机数：%d/%d，估算次数 %d != %d", arms, coaters, c.cardinality, first)
	}
	changed := cloned[0]
	capacity := *changed.Capacity
	capacity.GrossInputs = slices.Clone(capacity.GrossInputs)
	rate := &capacity.GrossInputs[0].RatePerMinute
	*rate = math.Nextafter(*rate, math.Inf(1))
	changed.Capacity = &capacity
	gotArms, gotCoaters := c.accessories(data, []quant.Production{changed}, 1, 1)
	wantArms, wantCoaters = buildcore.EstimateFactoryAccessories(data, []quant.Production{changed}, 1, 1)
	if c.cardinality != first+1 || gotArms != wantArms || gotCoaters != wantCoaters {
		t.Fatalf("真实毛流有变化必须走原算法，即使只差一个浮点单位：%d/%d，估算次数 %d", gotArms, gotCoaters, c.cardinality)
	}
}
