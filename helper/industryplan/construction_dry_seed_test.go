package industryplan

import (
	"context"
	"reflect"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestDryConstructionAddsOnlyNearestVacantSibling 验证优先复用干星，只补足最邻近的空旱星。
func TestDryConstructionAddsOnlyNearestVacantSibling(t *testing.T) {

	plan := quant.Result{Dataset: "Vanilla", MachineCount: 2048, FlowGraph: &quant.FlowGraph{}}
	for range 64 {
		plan.Productions = append(plan.Productions, quant.Production{RecipeID: 1, MachineID: 2302, MachineCount: 32})
	}
	seed := evaluated{policy: assignment{center: 1}, result: Result{Plan: plan, CenterPlanetID: 1,
		Planets: []PlanetPlan{{PlanetID: 1, Plan: plan, Mines: []Mine{{ItemID: 1000}}}, {PlanetID: 2}, {PlanetID: 3}}}}
	ref := seed.result
	ref.Planets = []PlanetPlan{{PlanetID: 1, Plan: quant.Result{MachineCount: 1024}}, {PlanetID: 2, Plan: quant.Result{MachineCount: 1024}}, {PlanetID: 3}}
	planets := map[int64]Planet{
		1: {ID: 1, StarID: 1, Buildable: true},
		2: {ID: 2, StarID: 1, Buildable: true, DrySurface: true, Position: [3]float64{20}},
		3: {ID: 3, StarID: 2, Buildable: true},
		4: {ID: 4, StarID: 1, Buildable: true, DrySurface: true, Position: [3]float64{10}},
		5: {ID: 5, StarID: 2, Buildable: true, DrySurface: true, Position: [3]float64{1}},
		6: {ID: 6, StarID: 1, Buildable: true, DrySurface: true, HasFactory: true, Position: [3]float64{1}},
		7: {ID: 7, StarID: 1, Buildable: true, DrySurface: true, Position: [3]float64{30}},
	}
	world := World{FactoryLandShare: func(context.Context, int64) (float64, bool) { return 0, false }}
	req := Request{Preference: "construction", ConstructionBeltLevel: 1, ConstructionInserterLevel: 1}
	sites := []int64{1, 2, 3, 4, 5, 6, 7}
	policy, added, ok := dryConstructionSeed(t.Context(), seed, ref, planets, sites, world, req)
	if !ok || added != 1 || !reflect.DeepEqual(policy.dryFactoryHosts, []int64{2, 4}) || len(policy.moves) != 64 || len(seed.policy.moves) != 0 {
		t.Fatalf("旱星承接分工不符，成功 %v，新增 %d，主机 %v，分工数 %d", ok, added, policy.dryFactoryHosts, len(policy.moves))
	}
	for _, id := range policy.moves {
		if id != 2 && id != 4 {
			t.Fatalf("制造去了不合格的星球 %d", id)
		}
	}
	req.CenterPlanetID = 1
	if _, _, ok := dryConstructionSeed(t.Context(), seed, ref, planets, sites, world, req); ok {
		t.Fatal("显式指定施工中心时仍启动备选")
	}
}

func TestDryConstructionAllowsQualifiedFreightAndRejectsUnfunded(t *testing.T) {

	before := Result{Status: "ready", AchievedTargets: []quant.Target{{ItemID: 6006, RatePerMinute: 2000}}, Planets: []PlanetPlan{{Plan: quant.Result{MachineCount: 1000}}}, Routes: []Route{{VesselLoad: 100, VesselPowerMW: 100, WarperRatePerMinute: 100}}}
	after := before
	after.Routes = []Route{{VesselLoad: 120, VesselPowerMW: 120, WarperRatePerMinute: 120}}
	if !acceptableDryConstruction(before, after, 0) {
		t.Fatal("拒绝原需求下有界的航运调整")
	}
	after.Routes[0].VesselLoad = 127
	if !acceptableDryConstruction(before, after, 0) {
		t.Fatal("施工候选的实际矿源缺口校验不应用运输代价替代")
	}
	after.Routes[0].VesselLoad = 100
	after.External = []External{{ItemID: 1007, Kind: "resource-shortfall", RatePerMinute: 1}}
	if acceptableDryConstruction(before, after, 0) {
		t.Fatal("把新增矿源缺口转嫁给玩家")
	}
}
