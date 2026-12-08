package industryplan

import (
	"context"
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
)

func TestSphereDryHostsReserveReceivers(t *testing.T) {

	plan := quant.Result{Dataset: "Vanilla", MachineCount: 2048, FlowGraph: &quant.FlowGraph{}}
	for range 64 {
		plan.Productions = append(plan.Productions, quant.Production{RecipeID: 1, MachineID: 2302, MachineCount: 32})
	}
	ids := productionBlockIDs(plan.Productions)
	seed := evaluated{policy: assignment{center: 101}, result: Result{Plan: plan, CenterPlanetID: 101, Planets: []PlanetPlan{
		{PlanetID: 101, Mines: []Mine{{ItemID: 1000}}, Photons: &PhotonPlan{Count: 10}, Plan: quant.Result{MachineCount: 1024}, BlockIDs: ids[:32]},
		{PlanetID: 102, Photons: &PhotonPlan{Count: 10}, Plan: quant.Result{MachineCount: 512}, BlockIDs: ids[32:48]},
		{PlanetID: 103, Plan: quant.Result{MachineCount: 512}, BlockIDs: ids[48:]},
	}}}
	planets := map[int64]Planet{
		101: {ID: 101, StarID: 1, Buildable: true},
		102: {ID: 102, StarID: 1, Buildable: true, DrySurface: true},
		103: {ID: 103, StarID: 1, Buildable: true, DrySurface: true},
		104: {ID: 104, StarID: 1, Buildable: true, DrySurface: true},
	}
	world := World{FactoryLandShare: func(context.Context, int64) (float64, bool) { return 1, true }}
	req := Request{Preference: "energy", Dyson: DysonSettings{Mode: "sphere"}, ConstructionBeltLevel: 1, ConstructionInserterLevel: 1}
	if !sphereDryEnabled(req, seed.result) {
		t.Fatal("自供大单未获选")
	}
	policy, added, ok := dryFactorySeed(t.Context(), seed, seed.result, planets, []int64{101, 102, 103, 104}, world, req, avoidReceiverSites)
	if !ok || added != 1 || !slices.Equal(policy.dryFactoryHosts, []int64{103, 104}) {
		t.Fatalf("实际承接点未知或占用接收星：%v, %d, %v", ok, added, policy.dryFactoryHosts)
	}
	for _, id := range policy.moves {
		if !slices.Contains(policy.dryFactoryHosts, id) {
			t.Fatalf("制造移到了接收星 %d", id)
		}
	}
	for _, id := range ids[48:] {
		if policy.moves[id] != 103 {
			t.Fatal("扰动已有旱星工序")
		}
	}
	if seed.result.Planets[0].Photons.Count != 10 || seed.result.Planets[1].Photons.Count != 10 {
		t.Fatal("调整了选定接收器合同")
	}
	req.Dyson.Mode = "external"
	if sphereDryEnabled(req, seed.result) {
		t.Fatal("污染外供分支")
	}
}
