package planet

import (
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
)

// TestCrossGroupSplitterBeltUsesNativeBox 复核实单捕获的相邻根节点与朝向，并交换两工区放置顺序。
func TestCrossGroupSplitterBeltUsesNativeBox(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	lat, _ := geometry.LatitudeStep32(geometry.Vanilla200)
	long, _ := geometry.PasteLongitudeStep32(0, geometry.Vanilla200)
	splitter := Object{Building: blueprint.Building{Index: 22449, ItemID: 2020, ModelIndex: 38, Yaw: 270,
		InputObjIdx: -1, OutputObjIdx: -1}, First: Position{Longitude: float64(long) * 878, Latitude: float64(lat) * 99}}
	splitter.Second = splitter.First
	belt := Object{Building: blueprint.Building{Index: 81558, ItemID: 2001, ModelIndex: 35,
		InputObjIdx: 81557, OutputObjIdx: 81559}, First: Position{Longitude: splitter.First.Longitude, Latitude: float64(lat) * 100, Height: 1}}
	belt.Second = belt.First
	forward := obstacleIndex{}
	forward.addElevatedBeltObstacles([]Object{splitter}, catalog)
	if !forward.crossGroupElevatedBeltConflict([]Object{belt}, catalog) {
		t.Fatal("missed elevated belt entering an earlier splitter box")
	}
	reverse := obstacleIndex{}
	reverse.addElevatedBeltObstacles([]Object{belt}, catalog)
	if !reverse.crossGroupElevatedBeltConflict([]Object{splitter}, catalog) {
		t.Fatal("missed splitter entering an earlier elevated belt")
	}
	separated := belt
	separated.First.Height = 10
	separated.Second = separated.First
	if forward.crossGroupElevatedBeltConflict([]Object{separated}, catalog) {
		t.Fatal("rejected separated high belt")
	}
	// 候选自身不参与查询。同一工区中的短接端口仍由原版终检判断。
	if (obstacleIndex{}).crossGroupElevatedBeltConflict([]Object{splitter, belt}, catalog) {
		t.Fatal("precheck compared records inside one incoming group")
	}
}

// TestCrossGroupAssemblerBeltUsesNativeBox 重建 I 版 3302 碰撞的相对坐标并交换先后工区。
func TestCrossGroupAssemblerBeltUsesNativeBox(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	lat, _ := geometry.LatitudeStep32(geometry.Vanilla200)
	long, _ := geometry.PasteLongitudeStep32(0, geometry.Vanilla200)
	assembler := Object{Building: blueprint.Building{Index: 53, ItemID: 2303, ModelIndex: 65, Yaw: 180,
		InputObjIdx: -1, OutputObjIdx: -1}, First: Position{Longitude: float64(long) * 489, Latitude: float64(lat) * 112}}
	assembler.Second = assembler.First
	belt := Object{Building: blueprint.Building{Index: 56, ItemID: 2001, ModelIndex: 35,
		InputObjIdx: -1, OutputObjIdx: -1}, First: Position{Longitude: float64(long) * 488, Latitude: float64(lat) * 113, Height: 2}}
	belt.Second = belt.First
	for _, pair := range [][2]Object{{assembler, belt}, {belt, assembler}} {
		var index obstacleIndex
		index.addElevatedBeltObstacles(pair[:1], catalog)
		if !index.crossGroupElevatedBeltConflict(pair[1:], catalog) {
			t.Fatalf("missed opposite group: have %d, testing %d", pair[0].Building.ItemID, pair[1].Building.ItemID)
		}
	}
	var existing obstacleIndex
	existing.addElevatedBeltObstacles([]Object{assembler}, catalog)
	belt.First.Height, belt.Second.Height = 10, 10
	if existing.crossGroupElevatedBeltConflict([]Object{belt}, catalog) {
		t.Fatal("rejected a belt above assembler clearance")
	}
}

// TestCrossGroupTeslaBeltUsesNativeBox 复现 2802 两个制造区的同经纬塔和第三层横向黄带。
func TestCrossGroupTeslaBeltUsesNativeBox(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	at := Position{Longitude: 0.6220353841781616, Latitude: -0.11938052624464035}
	tower := Object{Building: blueprint.Building{Index: 3356, ItemID: 2201, ModelIndex: 44, Yaw: 90, InputObjIdx: -1, OutputObjIdx: -1}, First: at, Second: at}
	belts := make([]Object, 3)
	for i := range belts {
		p := Position{Longitude: at.Longitude + float64(i-1)*0.006283164, Latitude: -0.11938051879405975, Height: 3}
		index := int32(38314 + i)
		belts[i] = Object{Building: blueprint.Building{Index: index, ItemID: 2001, ModelIndex: 35, InputObjIdx: index - 1, OutputObjIdx: index + 1}, First: p, Second: p}
	}
	var builtTower, builtBelts obstacleIndex
	builtTower.addElevatedBeltObstacles([]Object{tower}, catalog)
	builtBelts.addElevatedBeltObstacles(belts, catalog)
	if !builtTower.crossGroupElevatedBeltConflict(belts, catalog) || !builtBelts.crossGroupElevatedBeltConflict([]Object{tower}, catalog) {
		t.Fatal("未识别双向的跨工区带塔冲突")
	}
	for i := range belts {
		belts[i].First.Height = 10
		belts[i].Second = belts[i].First
	}
	if builtTower.crossGroupElevatedBeltConflict(belts, catalog) {
		t.Fatal("错误拒绝高于塔盒的传送带")
	}
}
