package build

// 文件职责：验证同一塔位各接线次序共享无权限净空结论的条件。
// 使用：逐项改动静态输入，同时对照动态节点和端口权限；边界：测试只读本地索引，不依赖特定成品、布局编号或时间预算。

import (
	"math"
	"testing"
)

// TestMallStationSpansSignature 职责：固定盒克隆可复用且任一输入变化都导致失效。使用：同时查半格、任意小数坐标的静态表；边界：不把实体身份与动态带节点借给下一份图。
func TestMallStationSpansSignature(t *testing.T) {
	machine := &placed{a: vector{1, 2, 3}}
	machine.record.ItemID, machine.record.ModelIndex, machine.record.Yaw = 2303, 65, 90
	arm := &placed{}
	arm.record.ItemID = 2011
	belt := conveyorTestBelt(vector{y: 1})
	b := &builder{policy: &assemblyPolicy{density: densityDense}, all: []*placed{machine, arm, belt}}
	var spans mallStationSpans
	cases := [][2]vector{{{}, {x: 1}}, {{y: .25}, {x: 1, y: .25}}}
	check := func(want bool) {
		t.Helper()
		index := &denseRoutePortIndex{}
		if !spans.lend(b, index) {
			t.Fatal("应使用平面密铺的静态边表")
		}
		for i, key := range cases {
			packed, half, clear, known := index.edges.lookup(key)
			if half != (i == 0) || known != want || known && clear != (i == 0) {
				t.Fatalf("静态表命中不符，键 %v，命中 %v，期望 %v", key, known, want)
			}
			index.edges.store(key, packed, half, i == 0)
		}
		spans.edges = index.edges
		for _, s := range spans.fixed {
			if s.entity != nil {
				t.Fatal("借出了固定实体的身份")
			}
		}
	}
	check(false)
	clone := *machine
	b.all[0] = &clone
	belt.a = vector{x: 17}
	arm.record.Yaw = 37
	check(true)
	clone.a.x = math.Nextafter(clone.a.x, 2)
	check(false)
	clone.a.y++
	check(false)
	clone.a.z++
	check(false)
	clone.record.Yaw++
	check(false)
	clone.record.ModelIndex++
	check(false)
	clone.record.ItemID++
	check(false)
	b.all = append(b.all, machine)
	check(false)
	b.all[0], b.all[3] = b.all[3], b.all[0]
	check(false)
	b.all = b.all[:3]
	check(false)
	check(true)
}

// TestMallStationSpansIsolation 职责：拒绝不同框架、密度、边界或已有独立边表的环境。使用：对带特许连接与无权限静态边交叉复核；边界：端口身份只影响当次真实判定。
func TestMallStationSpansIsolation(t *testing.T) {
	b := &builder{policy: &assemblyPolicy{density: densityDense}}
	var spans mallStationSpans
	for _, index := range []*denseRoutePortIndex{
		{strictBelts: true}, {polarFrame: &densePolarFrame{}}, {boundary: &denseBoundaryLayout{}},
		{edges: denseFractionalEdges{half: map[uint64]bool{1: true}}},
		{edges: denseFractionalEdges{other: map[[2]vector]bool{}}},
	} {
		if spans.lend(b, index) {
			t.Fatal("错误复用另一种路由场的边表")
		}
	}
	b.policy.density = densityStandard
	if spans.lend(b, &denseRoutePortIndex{}) {
		t.Fatal("普通密度复用了密铺表")
	}
	b.policy.density = densityDense
	index := &denseRoutePortIndex{}
	if !spans.lend(b, index) {
		t.Fatal("缺少静态表")
	}
	if !index.spanClearWithLinks(vector{}, vector{x: 1}, map[*placed][2]bool{new(placed): {true, false}}) {
		t.Fatal("无障碍样例意外阻塞")
	}
	if len(index.edges.half)+len(index.edges.other) != 0 {
		t.Fatal("将带权限边写入无权限表")
	}
	if !index.spanClear(vector{}, vector{x: 1}) || len(index.edges.half) != 1 {
		t.Fatal("无权限边对照没有写入")
	}
}
