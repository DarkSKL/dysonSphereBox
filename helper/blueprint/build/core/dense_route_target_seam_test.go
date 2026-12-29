package build

// 文件职责：检查密铺目标接头在地面与正上方均有独立带时的侧向换列。
// 使用：直接验证主端口枚举。边界：不调用备用寻路，不允许改变设备接桩、固定地面入口或层高上限。

import "testing"

// TestDenseTargetSeamRamp 职责：目标上升和直出均穿带时给侧向坡道保留整数接入点。
// 使用：两条已定直轨分别挡住前方与正上方。边界：原位置、固定入口与禁用上层的候选不变。
func TestDenseTargetSeamRamp(t *testing.T) {
	source, target := conveyorTestBelt(vector{3, 7, 0}), conveyorTestBelt(vector{3, 2, 0})
	inner := conveyorTestBelt(vector{3, 1, 0})
	target.output = inner
	index := &denseRoutePortIndex{planned: true, crossings: &conveyorOccupancy{}}
	env := transportEnvironment{maximum: vector{7, 8, 2}, densePorts: index, blocked: map[vector]bool{}}
	add := func(y, z float64) {
		p := conveyorTestBelt(vector{1.5, y, z})
		p.output = conveyorTestBelt(vector{4.5, y, z})
		index.crossings.add(p)
	}
	hasSide := func(fixed bool) bool {
		t.Helper()
		for _, portal := range env.densePortals(target, source, target, vector{y: 1}, false, fixed) {
			p := portal.points
			if len(p) != 3 || p[0] != target.a || p[1].y != target.a.y || p[1].z != target.a.z || p[1].x == target.a.x || p[2].x != p[1].x || p[2].y != target.a.y+1 || p[2].z != 1 {
				continue
			}
			if index.crossings.cost(p) >= conveyorCrossCost {
				t.Fatalf("侧向换列仍穿带 %v", p)
			}
			return true
		}
		return false
	}
	add(2.5, 0)
	if hasSide(false) {
		t.Fatal("仍可原位升层时不应扩展侧向坡道")
	}
	add(2, .5)
	if !hasSide(false) {
		t.Fatal("两个方向受阻后未保留正交侧向坡道")
	}
	if hasSide(true) {
		t.Fatal("改变了固定的地面入口")
	}
	env.maximum.z = 0
	if hasSide(false) || target.output != inner || target.input != nil || source.output != nil {
		t.Fatal("改写了原接桩或越过层限")
	}
}
