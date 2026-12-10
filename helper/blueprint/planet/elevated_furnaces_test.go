package planet

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/geometry"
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

// TestCrossGroupFurnaceBeltBothOrders 按实单整星退件的炉带相对坐标，核对先放带和先放炉的工区都能避让。
func TestCrossGroupFurnaceBeltBothOrders(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	lat, err := geometry.LatitudeStep32(geometry.Vanilla200)
	if err != nil {
		t.Fatal(err)
	}
	long, err := geometry.PasteLongitudeStep32(54*lat, geometry.Vanilla200)
	if err != nil {
		t.Fatal(err)
	}
	furnaceAt := Position{Longitude: float64(232 * long), Latitude: float64(53 * lat)}
	furnace := Object{Building: blueprint.Building{Index: 5254, ItemID: 2302, ModelIndex: 62, Yaw: 180, InputObjIdx: -1, OutputObjIdx: -1},
		First: furnaceAt, Second: furnaceAt, Module: "制造工区乙"}
	belts := make([]Object, 3)
	for i := range belts {
		at := Position{Longitude: float64(geometry.Radians(230+i) * long), Latitude: float64(54 * lat), Height: 2}
		b := blueprint.Building{Index: int32(3968 + i), ItemID: 2003, ModelIndex: 37, Yaw: 90, InputObjIdx: -1, OutputObjIdx: -1}
		if i < len(belts)-1 {
			b.OutputObjIdx, b.OutputToSlot = b.Index+1, 1
		}
		belts[i] = Object{Building: b, First: at, Second: at, Module: "制造工区甲"}
	}
	req := Request{PlanetID: 5002, Objects: append(slices.Clone(belts), furnace)}
	_, err = Build(t.Context(), req)
	var failure *Error
	if !errors.As(err, &failure) || failure.Code != "PLANET_GEOMETRY" || !strings.Contains(failure.Message, "GEN_E_COLLISION: 传送带") {
		t.Fatalf("整星原版规则应拒绝未相连的高架带与炉体相交：%v", err)
	}
	t.Log(failure.Message)
	forward, reverse := obstacleIndex{}, obstacleIndex{}
	forward.addElevatedBeltObstacles([]Object{furnace}, catalog)
	reverse.addElevatedBeltObstacles(belts, catalog)
	if !forward.crossGroupElevatedBeltConflict(belts, catalog) {
		t.Error("先放炉体后放高架带未拦住冲突")
	}
	if !reverse.crossGroupElevatedBeltConflict([]Object{furnace}, catalog) {
		t.Error("先放高架带后放炉体未拦住同一冲突")
	}

	// 同高度的一条原版连带整体移出炉盒后，双向工区预检和整星终检都应放行。
	for i := range belts {
		belts[i].First.Latitude += float64(6 * lat)
		belts[i].Second = belts[i].First
	}
	req.Objects = append(slices.Clone(belts), furnace)
	if _, err := Build(t.Context(), req); err != nil {
		t.Fatalf("无碰撞的连续带应通过终检：%v", err)
	}
	reverse = obstacleIndex{}
	reverse.addElevatedBeltObstacles(belts, catalog)
	if forward.crossGroupElevatedBeltConflict(belts, catalog) ||
		reverse.crossGroupElevatedBeltConflict([]Object{furnace}, catalog) {
		t.Fatal("合法连续带与炉体被误判为冲突")
	}
}
