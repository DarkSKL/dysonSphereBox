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

// TestManufacturingPrefixReplay 保留只追加的旧布局，在本次障碍、资源和局部编号不合适时仍走原搜索。
func TestManufacturingPrefixReplay(t *testing.T) {
	ctx := t.Context()
	input := ProductionRequest{Plan: industryplan.PlanetPlan{PlanetID: 5103, BlockIDs: []string{"a", "b"},
		Plan: quant.Result{Productions: []quant.Production{{RecipeID: 32, OutputCount: 740}, {RecipeID: 61, OutputCount: 200}}}},
		Resources: saveanalysis.PlanetResourceDetail{SHA256: "fixture", Tick: 10}}
	oldKey := manufacturingPlacementKey{planetID: 5103, seal: [32]byte{1}}
	newKey := manufacturingPlacementKey{planetID: 5103, seal: [32]byte{2}}
	oldMeta := manufacturingPrefixInput(input, 2)
	input.Plan.BlockIDs = append(input.Plan.BlockIDs, "c")
	input.Plan.Plan.Productions = append(input.Plan.Plan.Productions, quant.Production{RecipeID: 104, OutputCount: 32})
	objects := []Object{{First: Position{Longitude: .2, Latitude: .2}, Second: Position{Longitude: .2, Latitude: .2},
		Building: blueprint.Building{ItemID: 2302, ModelIndex: 62, Index: 5, InputObjIdx: -1, OutputObjIdx: -1, Parameters: []int32{10}}}}
	p := []build.BoundaryPort{{BuildingIndex: 5, ItemID: 1112, RatePerMinute: 200}}
	var cache manufacturingPlacementCache
	for _, verified := range []bool{false, true} {
		entry := cache.prepareFast(oldKey, objects, p, "", 0, 0, false, false)
		entry.prefix = oldMeta
		if _, ok := cache.lookupManufacturingPrefix(newKey, input); ok {
			t.Fatal("unfinished prefix was published")
		}
		cache.finishFast(entry, verified)
		if _, ok := cache.lookupManufacturingPrefix(newKey, input); ok != verified {
			t.Fatal("prefix publication ignored final verification")
		}
	}
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	req := &Request{PlanetID: 5103, Objects: []Object{{Building: blueprint.Building{Index: 11}}}}
	var ports []build.BoundaryPort
	occupied := newObstacleIndex([]Obstacle{{Position: objects[0].First, Radius: 5}})
	if _, ok := replayManufacturingPrefix(ctx, req, input, &cache, newKey, &occupied, catalog, &ports); ok || len(req.Objects) != 1 || len(ports) != 0 {
		t.Fatal("blocked reuse changed candidate")
	}
	occupied = newObstacleIndex(nil)
	got, ok := replayManufacturingPrefix(ctx, req, input, &cache, newKey, &occupied, catalog, &ports)
	if !ok || got.prefix.rows != 2 || len(req.Objects) != 2 || req.Objects[1].Building.Index != 12 || ports[0].BuildingIndex != 12 {
		t.Fatalf("replay must rebase private entity and port indices: %t %+v %+v", ok, req.Objects, ports)
	}
	input.Plan.Plan.Productions[0].OutputCount++
	if _, ok := cache.lookupManufacturingPrefix(newKey, input); ok {
		t.Fatal("changed physical contract reused old geometry")
	}
	input.Plan.Plan.Productions[0].OutputCount--
	input.Resources.Tick++
	if _, ok := cache.lookupManufacturingPrefix(newKey, input); ok {
		t.Fatal("changed snapshot reused old geometry")
	}
	input.Resources.Tick--
	if _, ok := cache.lookupManufacturingPrefix(manufacturingPlacementKey{planetID: 5103, reverse: true}, input); ok {
		t.Fatal("different mining orientation reused old geometry")
	}
}

// TestManufacturingPrefixExternalLinks 不允许跨越原前缀的外部引用借新对象编号指向其它实体。
func TestManufacturingPrefixExternalLinks(t *testing.T) {
	obj := Object{Building: blueprint.Building{Index: 5, InputObjIdx: 4, OutputObjIdx: -1}}
	entry := manufacturingPlacement{objects: []Object{obj}}
	if rebaseManufacturingPrefix(&entry) {
		t.Fatal("accepted reference to discarded old mining object")
	}
	entry.objects[0].Building.InputObjIdx = -1
	entry.boundary = []build.BoundaryPort{{BuildingIndex: 7}}
	if rebaseManufacturingPrefix(&entry) {
		t.Fatal("accepted boundary outside cached manufacturing prefix")
	}
}
