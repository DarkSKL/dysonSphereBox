package planet

import (
	"math"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
)

func TestTemplatePlacementRadiiPreserveConflicts(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	objects := []Object{
		{Building: blueprint.Building{ItemID: 2309, ModelIndex: 64}, First: Position{Longitude: .1}, Second: Position{Longitude: .1}},
		{Building: blueprint.Building{ItemID: 2104, ModelIndex: 50}, First: Position{Longitude: .3}, Second: Position{Longitude: .3}},
		{Building: blueprint.Building{Index: 2, ItemID: 2001, ModelIndex: 35, OutputObjIdx: 3}, First: Position{Longitude: .5}, Second: Position{Longitude: .5}},
		{Building: blueprint.Building{Index: 3, ItemID: 2001, ModelIndex: 35, OutputObjIdx: -1}, First: Position{Longitude: .55}, Second: Position{Longitude: .55}},
		{Building: blueprint.Building{ItemID: 2310, ModelIndex: -1}, First: Position{Longitude: .8}, Second: Position{Longitude: .81}},
	}
	original := append([]Object(nil), objects...)
	var cache templatePlacementRadii
	mid, err := world(Position{Longitude: .525})
	if err != nil {
		t.Fatal(err)
	}
	enemy := placement.Box{Center: placement.Vector{float64(mid.X), float64(mid.Y), float64(mid.Z)},
		HalfSize: placement.Vector{.7, .7, .7},
		Axes:     [3]placement.Vector{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}}
	conflicts, clear := 0, 0
	for _, idx := range []obstacleIndex{
		newObstacleIndex(nil),
		newObstacleIndex([]Obstacle{{Position: Position{Longitude: .3}, Radius: .4, stationItem: 2104, plannedStation: true}}),
		newObstacleIndex([]Obstacle{{Position: Position{Longitude: .525}, Radius: .5, surfaceOnly: true}}),
		newObstacleIndex([]Obstacle{{Position: Position{Longitude: .8}, Radius: 1}}),
		newObstacleIndex([]Obstacle{{enemyBox: &enemy}}),
	} {
		for _, delta := range []float64{-2 * math.Pi, 0, .02, math.Pi, 2 * math.Pi} {
			for i := range objects {
				objects[i].First.Longitude = original[i].First.Longitude + delta
				objects[i].Second.Longitude = original[i].Second.Longitude + delta
			}
			want := placementConflict(objects, idx, catalog)
			got := cache.conflicts(objects, idx, catalog)
			if got != want {
				t.Fatalf("longitude offset=%v: got %v want %v", delta, got, want)
			}
			if got {
				conflicts++
			} else {
				clear++
			}
		}
	}
	if conflicts == 0 || clear == 0 {
		t.Fatal("没有覆盖合法和冲突候选")
	}
	objects[0].First.Latitude = math.NaN()
	if !cache.conflicts(objects, newObstacleIndex(nil), catalog) {
		t.Fatal("无效坐标须拒绝")
	}
	for i, obj := range objects {
		if math.Float64bits(cache.values[i]) != math.Float64bits(groundRadius(catalog, obj.Building)) {
			t.Fatalf("模型半径不严格相等：%d", i)
		}
	}
}

// TestTemplatePlacementRadiusEnemySpan 检查两个合法端点间的静态敌盒；跨纬度后，合法邻位必须重新判断。
func TestTemplatePlacementRadiusEnemySpan(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	worldCenter, err := world(Position{})
	if err != nil {
		t.Fatal(err)
	}
	box := placement.Box{Center: placement.Vector{float64(worldCenter.X), float64(worldCenter.Y), float64(worldCenter.Z)},
		HalfSize: placement.Vector{.55, .55, .55},
		Axes:     [3]placement.Vector{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}}
	occupied := newObstacleIndex([]Obstacle{{enemyBox: &box}})
	a, b := Position{Longitude: -.007}, Position{Longitude: .007}
	belts := []Object{
		{Building: blueprint.Building{Index: 1, ItemID: 2001, ModelIndex: 35, OutputObjIdx: 2}, First: a, Second: a},
		{Building: blueprint.Building{Index: 2, ItemID: 2001, ModelIndex: 35, OutputObjIdx: -1}, First: b, Second: b},
	}
	first, err := world(a)
	if err != nil {
		t.Fatal(err)
	}
	second, err := world(b)
	if err != nil {
		t.Fatal(err)
	}
	cell := func(p geometry.WorldPoint) [3]int {
		return [3]int{obstacleCell(float64(p.X)), obstacleCell(float64(p.Y)), obstacleCell(float64(p.Z))}
	}
	if cell(first) == cell(second) {
		t.Fatal("连接段两端应分处不同敌方障碍桶")
	}
	var cache templatePlacementRadii
	for _, lat := range []float64{0, 0, .015, 0} {
		for i := range belts {
			belts[i].First.Latitude = lat
			belts[i].Second.Latitude = lat
			p, err := world(belts[i].First)
			if err != nil || occupied.conflicts(p, groundRadius(catalog, belts[i].Building)) {
				t.Fatalf("端点不应命中，纬格 %.3f、建筑 %d", lat, i)
			}
		}
		want := lat == 0
		if got := cache.conflicts(belts, occupied, catalog); got != want || got != placementConflict(belts, occupied, catalog) {
			t.Fatalf("连接段纬度 %.3f：命中 %t、应为 %t", lat, got, want)
		}
	}
}
