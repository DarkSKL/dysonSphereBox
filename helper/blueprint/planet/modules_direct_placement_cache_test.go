package planet

import (
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/saveanalysis"
)

// TestDirectPlacementAcrossContracts 保留不变组的精确合同，并在当前占地上重新核查该组。
func TestDirectPlacementAcrossContracts(t *testing.T) {
	ctx := t.Context()
	input := ProductionRequest{Plan: industryplan.PlanetPlan{PlanetID: 1303, Plan: quant.Result{
		Productions: []quant.Production{{RecipeID: 32, OutputCount: 740}, {RecipeID: 61, OutputCount: 200}, {RecipeID: 62, OutputCount: 40}},
	}}, Resources: saveanalysis.PlanetResourceDetail{SHA256: "fixture"}}
	group := []int{1, 2}
	reg := build.DensityLatitudeOption{Value: "equator"}
	key := directPlacementSeal(input, group, 2, reg)
	input.Plan.Plan.Productions[0].OutputCount = 743
	if directPlacementSeal(input, group, 2, reg) != key {
		t.Fatal("未入组工序不应影响已核验组合")
	}
	input.Plan.Plan.Productions[1].OutputCount = 201
	if directPlacementSeal(input, group, 2, reg) == key {
		t.Fatal("组合自身物料变化仍命中")
	}
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	p := Position{Longitude: .1, Latitude: .1}
	objects := []Object{{First: p, Second: p, Building: blueprint.Building{
		ItemID: 2302, ModelIndex: 62, Index: 0, InputObjIdx: -1, OutputObjIdx: -1, Parameters: []int32{10},
	}}}
	cache := &placedDirectCache{}
	cache.remember(key, objects, moduleTemplate{generated: build.Result{LogisticsSummary: &build.LogisticsSummary{
		ExternalPorts: []build.BoundaryPort{{BuildingIndex: 0, ItemID: 1112, RatePerMinute: 200}},
	}}})
	req := &Request{PlanetID: 1303}
	got, ok := cache.replay(ctx, key, req, newObstacleIndex(nil), catalog)
	if !ok {
		t.Fatal("当前无新占地，原组合应可复用")
	}
	got.objects[0].Building.Parameters[0] = 20
	again, ok := cache.replay(ctx, key, req, newObstacleIndex(nil), catalog)
	if !ok || again.objects[0].Building.Parameters[0] != 10 || again.ports[0].RatePerMinute != 200 {
		t.Fatal("实体参数或精确带口被改写")
	}
	if _, ok := cache.replay(ctx, key, req, newObstacleIndex([]Obstacle{{Position: p, Radius: 5}}), catalog); ok {
		t.Fatal("该工地的最新占地挡住原实体，必须恢复正常选址")
	}
	req.Objects = []Object{{Building: blueprint.Building{Index: 9}}}
	var ports []build.BoundaryPort
	occupied := newObstacleIndex(nil)
	attachManufacturing(req, again.objects, again.ports, again.version, &occupied, catalog, &ports)
	if req.Objects[1].Building.Index != 10 || ports[0].BuildingIndex != 10 || ports[0].RatePerMinute != 200 {
		t.Fatal("缓存带口与实体须按本次前置设备的编号一同偏移")
	}
}
