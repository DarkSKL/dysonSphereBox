package industryplan

import (
	"fmt"
	"testing"

	"DysonSphereBox/helper/quant"
)

func TestDryFreightOverflowUsesExistingEndpointsAndKeepsOriginal(t *testing.T) {
	donor := PlanetPlan{PlanetID: 1, Power: &PowerPlan{FacilityID: 2210}}
	for i := range 37 {
		donor.BlockIDs = append(donor.BlockIDs, fmt.Sprintf("block-%d", i))
		donor.Plan.MachineCount += 32
		donor.Plan.Productions = append(donor.Plan.Productions, quant.Production{
			MachineCount: 32, Inputs: []quant.ItemRate{{ItemID: 1001, RatePerMinute: 120}},
		})
	}
	book := Result{
		Planets:     []PlanetPlan{donor, {PlanetID: 2}, {PlanetID: 3}},
		Routes:      []Route{{FromPlanetID: 2, ToPlanetID: 1, ItemID: 1001, RatePerMinute: 4440, Distance: 100}},
		EnergyNeeds: []quant.ItemRate{{ItemID: 1803, RatePerMinute: 10}},
	}
	planets := map[int64]Planet{1: {ID: 1}, 2: {ID: 2, Position: [3]float64{100}}, 3: {ID: 3, Position: [3]float64{200}}}
	before := assignment{moves: map[string]int64{"block-0": 1}, preferredAutoPower: map[int64]int{1: 2211}}
	balanced := before
	balanced.factoryLand = map[int64]float64{1: 1, 2: 1, 3: 1}
	req := Request{EnablePower: true, EnableFuel: true, Energy: EnergySettings{Default: EnergyChoice{Mode: "auto"}}}
	if _, ok := dryFreightOverflow(t.Context(), before, balanced, book, planets, req); ok {
		t.Fatal("未勾选充分开发不得改变普通分工")
	}
	req.DevelopFully = true
	policy, ok := dryFreightOverflow(t.Context(), before, balanced, book, planets, req)
	if !ok || policy.moves["block-0"] != 2 || policy.moves["block-2"] != 2 || policy.moves["block-3"] != 1 {
		t.Fatalf("不应重置原工地，应只迁走有原供货航路的三个工序块：%v", policy.moves)
	}
	if before.moves["block-0"] != 1 || len(before.moves) != 1 || before.preferredAutoPower[1] != 2211 || policy.preferredAutoPower[1] != 2210 {
		t.Fatal("候选的迁移或电源初值改写了原策略")
	}
	policy.initialFuel[0].RatePerMinute = 99
	if book.EnergyNeeds[0].RatePerMinute != 10 {
		t.Fatal("燃料初值必须独立，不得改写已有闭环")
	}
	for _, enabled := range []bool{false, true, true} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			t.Parallel()
			other := req
			other.DevelopFully = enabled
			replay, ok := dryFreightOverflow(t.Context(), before, balanced, book, planets, other)
			if ok != enabled {
				t.Fatalf("不同订单的充分开发状态串用：%v / %v", enabled, ok)
			}
			if ok {
				replay.moves["block-0"] = 4
				replay.preferredAutoPower[1] = 2203
			}
			if before.moves["block-0"] != 1 || before.preferredAutoPower[1] != 2211 {
				t.Fatal("并发候选改写了同一只读分工")
			}
		})
	}
}

func TestFreightNotIncreasedRejectsWorseClosedLoop(t *testing.T) {
	before := Result{Routes: []Route{{VesselLoad: 20, WarperRatePerMinute: 10}}}
	for _, bad := range []Route{{VesselLoad: 21, WarperRatePerMinute: 9}, {VesselLoad: 19, WarperRatePerMinute: 11}} {
		if freightNotIncreased(before, Result{Routes: []Route{bad}}) {
			t.Fatalf("不能因削峰而优先接受变差的闭环航运：%+v", bad)
		}
	}
	if !freightNotIncreased(before, Result{Routes: []Route{{VesselLoad: 19, WarperRatePerMinute: 9}}}) {
		t.Fatal("实际船时与翘曲都减少，应允许进入原施工核验")
	}
}
