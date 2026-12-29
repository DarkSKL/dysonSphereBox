package build

// 文件职责：验证同一经向格距和跨纬带两类行位置引导的边界。
// 使用：构造实际机位相同而下沿供电悬伸不同的两列。边界：不模拟整组碰撞或人工调高窗口。

import "testing"

// TestDirectCapacityBands 职责：区分同纬对齐机组中心和跨带对齐外包。
// 使用：比较两列真实机排的首组落位。边界：跨带仅给出预试位置，球面净距和坡度仍须单独验证。
func TestDirectCapacityBands(t *testing.T) {
	for _, tc := range []struct {
		height, start, count int
		phase                float64
	}{{151, -75, 18, 2}, {208, -103, 24, 0}} {
		b := &builder{polarFrame: &densePolarFrame{height: tc.height, start: tc.start, segments: 200}}
		units := make([]polarUnitOccupancy, tc.count)
		for i := range units {
			p := polarUnitOccupancy{unit: distributorGridTestCell(0), low: vector{y: -1}, high: vector{22, 11, 0}}
			if i == tc.count/2 {
				p.low.y = -3
				p.high.y = 9
			}
			units[i] = p
		}
		q := b.directCapacityOrigins(units)
		if len(q) != tc.count {
			t.Fatalf("缺少引导 %v", tc)
		}
		first, second := q[0], q[tc.count/2]
		if second.x <= first.x || first.y-second.y != tc.phase {
			t.Fatalf("整列相位与实际机位不符 %v %v %v", tc, first, second)
		}
	}
}

// TestDirectCapacityConflict 职责：识别需要放宽局部高度的已有交叉。使用：比较整排与普通方案。
// 边界：包含真实源头，分层越过和共享端点不应导致额外试装。
func TestDirectCapacityConflict(t *testing.T) {
	c := &conveyorOccupancy{bins: make(map[[3]int]*conveyorJunction)}
	c.register(conveyorLine(vector{x: 1, y: -1}, vector{x: 1, y: 1}))
	env := &transportEnvironment{densePorts: &denseRoutePortIndex{boundary: &denseBoundaryLayout{}, crossings: c}}
	line := []vector{{x: 2}}
	if env.directCapacityCrossed(vector{}, line) {
		t.Fatal("原规格误触发")
	}
	env.densePorts.boundary.capacityGrid = true
	if !env.directCapacityCrossed(vector{}, line) {
		t.Fatal("遗漏从真实源头出发的首段")
	}
	if env.directCapacityCrossed(vector{z: 1}, []vector{{x: 2, z: 1}}) || env.directCapacityCrossed(vector{x: 1, y: 1}, []vector{{x: 2, y: 1}}) {
		t.Fatal("分层与共端不应触发")
	}
}
