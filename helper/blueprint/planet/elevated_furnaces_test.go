package planet

import (
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/placement"
)

// TestFrozenAFElevatedBeltCrossesOtherFurnace 用完整星图截获的两个原始工区落点复现宽判漏检。
func TestFrozenAFElevatedBeltCrossesOtherFurnace(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	furnace := Object{Building: blueprint.Building{ItemID: 2302, ModelIndex: 62, InputObjIdx: -1, OutputObjIdx: -1}, First: Position{Longitude: 5.654867172241211, Latitude: .08168141543865204}, Module: "older"}
	furnace.Second = furnace.First
	belt := Object{Building: blueprint.Building{Index: 1, ItemID: 2003, ModelIndex: 37, Yaw: 90, InputObjIdx: -1, OutputObjIdx: -1}, First: Position{Longitude: 5.661149978637695, Latitude: .08168141543865204, Height: 2}, Module: "incoming"}
	belt.Second = belt.First
	idx := newObstacleIndex(extendOccupancy(Request{Objects: []Object{furnace}}, catalog))
	if placementConflict([]Object{belt}, idx, catalog) {
		t.Fatal("old broad check unexpectedly rejects actual witness")
	}
	idx.addElevatedBeltObstacles([]Object{furnace}, catalog)
	if !idx.crossGroupElevatedBeltConflict([]Object{belt}, catalog) {
		t.Fatal("missed captured elevated belt collision")
	}
	belt.First.Longitude += .10
	belt.Second = belt.First
	if idx.crossGroupElevatedBeltConflict([]Object{belt}, catalog) {
		t.Fatal("rejected a separated belt")
	}
}
