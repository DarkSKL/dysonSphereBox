package planet

import (
	"reflect"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/saveanalysis"
)

// TestManualImportPeerDoesNotChangeBlueprint 实建同一制造工地、只换对端，核对原版塔参数与所有连接。
func TestManualImportPeerDoesNotChangeBlueprint(t *testing.T) {
	ctx := t.Context()
	plan, err := quant.Solve(ctx, quant.Request{Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 30}}})
	if err != nil {
		t.Fatal(err)
	}
	input := ProductionRequest{
		Plan: industryplan.PlanetPlan{PlanetID: 101, ManualRoutes: true, Plan: plan, Ports: []industryplan.Port{
			{ItemID: 1001, Kind: "import", RatePerMinute: 30, StorageItems: 120, PeerPlanetID: 102},
			{ItemID: 1101, Kind: "delivery", RatePerMinute: 30},
		}},
		Resources: saveanalysis.PlanetResourceDetail{Planet: saveanalysis.PlanetResourceSummary{PlanetID: 101}, Terrain: dryTerrain()},
		Options:   ProductionOptions{Profile: "low"},
	}
	a, err := Generate(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	input.Plan.Ports[0].PeerPlanetID = 203
	b, err := Generate(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	first, err := blueprint.Decode(a.Blueprint, true)
	if err != nil {
		t.Fatal(err)
	}
	second, err := blueprint.Decode(b.Blueprint, true)
	if err != nil {
		t.Fatal(err)
	}
	first.CreatedAt, second.CreatedAt = "", ""
	first.Checksum, second.Checksum = "", ""
	first.EnvelopeFields, second.EnvelopeFields = nil, nil
	if a.Anchor != b.Anchor || a.Direction != b.Direction || !reflect.DeepEqual(first, second) {
		t.Fatal("手动收货的对端星不得隐式改变原版蓝图施工数据")
	}
	if reflect.DeepEqual(a.Actual.Ports, b.Actual.Ports) || industryplan.CheckSiteWitness(input.Plan, b.Actual) != nil {
		t.Fatal("重建回执必须随真实供货对端而变")
	}
}
