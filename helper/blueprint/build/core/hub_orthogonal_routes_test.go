package build

// 文件职责：验证街道长带实际生成横纵边，并尊重铺设高度及既有带净空。
// 使用：固定锚点重接的回归测试；边界：构造最小带图，复用实际带段与净距索引。

import (
	"context"
	"math"
	"testing"

	"DysonSphereBox/helper/blueprint"
)

// TestHubOrthogonalBridge 职责：验证跨越既有带的横纵直角桥保留锚点和净距。
// 使用：回归检测跨排长斜线；边界：地面走廊全部受阻，只有允许合法抬升时才有候选。
func TestHubOrthogonalBridge(t *testing.T) {
	entities := make([]*placed, 0, 15)
	for y := -3; y <= 11; y++ {
		node := &placed{a: vector{x: 6, y: float64(y)}, record: blueprint.Building{ItemID: 2003}}
		if len(entities) > 0 {
			connect(entities[len(entities)-1], node)
		}
		entities = append(entities, node)
	}
	b := builder{policy: &assemblyPolicy{density: densityStandard}, all: entities}
	index, err := b.newDenseRoutePortIndex(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	env := transportEnvironment{
		densePorts: index,
		minimum:    vector{x: -3, y: -2},
		maximum:    vector{x: 15, y: 10},
	}
	head := &placed{a: vector{}}
	tail := &placed{a: vector{x: 12, y: 8}}
	previous := &placed{a: vector{x: -1}}
	next := &placed{a: vector{x: 12, y: 9}}
	if points, _ := env.hubOrthogonalAlternatives(head, tail, previous, next, 40, 50); len(points) != 0 {
		t.Fatalf("带段净空拦截失效，路径 %v", points)
	}
	env.maximum.z = 3
	points, _ := env.hubOrthogonalAlternatives(head, tail, previous, next, 40, 50)
	if len(points) < 3 || points[0] != head.a || points[len(points)-1] != tail.a {
		t.Fatalf("合法桥路线缺失或改动了锚点，路径 %v", points)
	}
	previousAxis, turns := 0, 0
	raised := false
	for i, p := range points[1:] {
		from := points[i]
		x, y := math.Abs(p.x-from.x), math.Abs(p.y-from.y)
		if min(x, y) > 1e-8 {
			t.Fatalf("路线出现斜向区段 %v -> %v", from, p)
		}
		axis := 1
		if y > x {
			axis = 2
		}
		if previousAxis != 0 && previousAxis != axis {
			turns++
		}
		previousAxis = axis
		raised = raised || p.z > 0
	}
	if !raised || turns < 1 || turns > 2 {
		t.Fatalf("跨排桥应抬升并保持一至两个折角，路径 %v", points)
	}
}

// TestStationDiagonalRanking 职责：复核成品择优确实区分长斜带、短接驳和汇入口；使用：塔候选及端口精修；边界：分拣器和其他区域的局部坐标不能延长一条带。
func TestStationDiagonalRanking(t *testing.T) {
	records := make([]blueprint.Building, 12)
	for i := range records {
		records[i] = blueprint.Building{Index: int32(i), ItemID: 2003, OutputObjIdx: int32(i + 1),
			LocalOffset: blueprint.Point{X: float32(i), Y: float32(i)}}
	}
	records[11].OutputObjIdx = -1
	flyover := LayoutMetrics{acceptedAspect: 2.5, preferredAspect: 1.4, EnvelopeArea: 900, EnvelopeAspectRatio: 1,
		TotalBeltLengthMeters: 90, entityCount: 100, stationDiagonalRuns: stationDiagonalRuns(records)}
	if flyover.stationDiagonalRuns != 1 {
		t.Fatal("连续带节点构成的长斜带应只计一次")
	}
	rightAngle := flyover
	for i := range records {
		records[i].LocalOffset = blueprint.Point{X: float32(min(i, 5)), Y: float32(max(i-5, 0))}
	}
	rightAngle.stationDiagonalRuns = stationDiagonalRuns(records)
	rightAngle.TotalBeltLengthMeters = 96
	if rightAngle.stationDiagonalRuns != 0 || !betterLayoutCandidate(rightAngle, 2, flyover, 2, true) ||
		!BetterStationRefinement(2, rightAngle, 2, flyover) || betterLayoutCandidate(rightAngle, 3, flyover, 2, true) {
		t.Fatal("同塔数应选正交走线，多塔不能靠省斜带胜出")
	}
	for i := range records {
		records[i].LocalOffset = blueprint.Point{X: float32(i), Y: float32(i)}
	}
	// 两条不超过五节的斜接，中间有另一条带汇入，不应拼接为一次长距离斜跨。
	records = append(records, blueprint.Building{Index: 12, ItemID: 2003, OutputObjIdx: 5, LocalOffset: blueprint.Point{X: 5, Y: 6}})
	records[10].OutputObjIdx = -1
	if stationDiagonalRuns(records) != 0 {
		t.Fatal("汇入口两侧的短接不能按连续斜带计数")
	}
}
