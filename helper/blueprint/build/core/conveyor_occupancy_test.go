package build

// 文件职责：验证密铺带段的候选私有占位及侧接选择。
// 使用：验证整数边、分数边、相交、共享端点和分层跨越；边界：软代价与物理硬校验分别验证，不改变任一真实设备。

import (
	"slices"
	"testing"
)

// conveyorTestBelt 职责：生成测试中的已知带节点。使用：以真实带物品声明连接；边界：仅用于几何与路由单元试验。
func conveyorTestBelt(p vector) *placed {
	b := &placed{a: p}
	b.record.ItemID = 2001
	return b
}

// TestConveyorOccupancy 职责：区分独立穿越、共线重合、层间跨越与正常合流。使用：覆盖缓存先命中后新增占位；边界：同一连接重复登记不改变代价。
func TestConveyorOccupancy(t *testing.T) {
	var c conveyorOccupancy
	a, b := vector{-1, 0, 0}, vector{}
	add := func(p, q vector) {
		u := conveyorTestBelt(p)
		u.output = conveyorTestBelt(q)
		before := len(c.lines)
		c.add(u)
		c.add(u)
		if len(c.lines) != before+1 {
			t.Fatal("重复登记")
		}
	}
	add(vector{-.5, -.5, 1}, vector{-.5, .5, 1})
	add(b, vector{0, 1, 0})
	check := func(want float64) {
		if c.step(a, b, 2, true) != want || c.step(b, a, 0, true) != want || c.segment(a, b) != want || c.segment(b, a) != want {
			t.Fatal("双向或分数代价不一致", want)
		}
	}
	check(0)
	add(vector{-.5, -.5, 0}, vector{-.5, .5, 0})
	check(conveyorCrossCost)
	add(vector{-.2, 0, 0}, vector{-1.2, 0, 0})
	check(conveyorOverlapCost)
	if c.segment(vector{-.5, .25, -1}, vector{-.5, .25, 1}) != conveyorCrossCost {
		t.Fatal("未识别竖向穿越")
	}
}

// TestConveyorOccupancySearch 职责：在展开阶段选择不穿越的可行路线。使用：直接路径存在独立交叉时可从旁侧通过；边界：堵死旁路后仍可回到原可行路径，不把软代价当成禁行。
func TestConveyorOccupancySearch(t *testing.T) {
	env := transportEnvironment{maximum: vector{3, 1, 0}}
	intent := &conveyorIntent{occupancy: &conveyorOccupancy{}}
	p := conveyorTestBelt(vector{1.5, -.5, 0})
	p.output = conveyorTestBelt(vector{1.5, .5, 0})
	intent.occupancy.add(p)
	goals := []transportDestination{{point: vector{3, 0, 0}}}
	path, index, _ := env.findTransportDestinationPathWithSuffix(t.Context(), vector{}, goals, nil, nil, intent)
	if index != 0 || len(path) != 6 || intent.occupancy.cost(path) != 0 {
		t.Fatal("没有选取旁路", path)
	}
	env.blocked = map[vector]bool{{1, 1, 0}: true}
	path, index, _ = env.findTransportDestinationPathWithSuffix(t.Context(), vector{}, goals, nil, nil, intent)
	if index != 0 || len(path) != 4 || intent.occupancy.cost(path) != conveyorCrossCost {
		t.Fatal("错误删除原可行路径", path)
	}
}

// TestConveyorVisiblePort 职责：两个同向平行接口相邻时可直接侧接。使用：保留真实分数端口；边界：首尾没有重复新节点，禁止篡改连接和占位。
func TestConveyorVisiblePort(t *testing.T) {
	source, target := conveyorTestBelt(vector{1, 1.75, 0}), conveyorTestBelt(vector{1, 1, 0})
	source.input = conveyorTestBelt(vector{0, 1.75, 0})
	target.output = conveyorTestBelt(vector{2, 1, 0})
	env := transportEnvironment{maximum: vector{4, 4, 2}, densePorts: &denseRoutePortIndex{planned: true}}
	route := &transportRoute{start: source, end: target, from: &transportRow{}, to: &transportRow{}}
	// 使用真实厂内接口类型，避免借用外供单向直出的专用权限。
	points := env.tryConveyorAisle(route)
	if !slices.Equal(points, []vector{target.a}) || source.output != nil || target.input != nil {
		t.Fatal("相邻端口未直接连接或提前写入实体", points)
	}
}

// TestConveyorSelfVisibility 职责：验证首末接头与中间段不能同层自穿。使用：含分数端点、单点接触、正长度重合与真正分层；边界：普通相邻转角合法。
func TestConveyorSelfVisibility(t *testing.T) {
	cross := []vector{{0, 0, 0}, {-1, .25, 0}, {-1, -.75, 0}, {-.5, .25, 0}}
	if conveyorSimplePath(cross) || conveyorJoinClear(cross[:2], cross[2:]) {
		t.Fatal("首尾接段穿过彼此")
	}
	bridge := slices.Clone(cross)
	bridge[2].z, bridge[3].z = 1, 1
	if !conveyorSimplePath(bridge) || !conveyorJoinClear(bridge[:2], bridge[2:]) {
		t.Fatal("误删已分层通过的路线")
	}
	if conveyorSimplePath([]vector{{}, {1, 0, 0}, {.25, 0, 0}}) {
		t.Fatal("相邻反向重叠")
	}
	if !conveyorSimplePath([]vector{{}, {1, 0, 0}, {2, 0, 0}, {2, 1, 0}}) {
		t.Fatal("普通接头被拒绝")
	}
}

// TestConveyorHalfLevelCorner 职责：近距离反向端口的短腿必须拥有真实净距。使用：候选从正交投影交点接入；边界：不允许用小于米制阈值的平面贴点凑成拐角。
func TestConveyorHalfLevelCorner(t *testing.T) {
	source, target := conveyorTestBelt(vector{2, 1.5, 0}), conveyorTestBelt(vector{1.5, 1.75, 0})
	source.input = conveyorTestBelt(vector{3, 1.5, 0})
	target.output = conveyorTestBelt(vector{2.5, 1.75, 0})
	env := transportEnvironment{maximum: vector{4, 4, 2}, densePorts: &denseRoutePortIndex{planned: true}}
	route := &transportRoute{start: source, end: target, from: &transportRow{}, to: &transportRow{}}
	points := env.tryConveyorAisle(route)
	if len(points) != 2 || points[0].z != .5 || points[1] != target.a {
		t.Fatalf("近端口没有按实际三维净距相接 %v", points)
	}
	full := append([]vector{source.a}, points...)
	if !env.densePathClear(full, source, target) || !conveyorSimplePath(full) {
		t.Fatal("短接未通过完整检查")
	}
}

// TestConveyorAdjacentPorts 职责：按固定头的前驱和后继判断单跨接驳。使用：覆盖共线、拒绝双侧斜接、反向、未知朝向、净空和已有交叉；边界：不更新任一端口的既有连接。
func TestConveyorAdjacentPorts(t *testing.T) {
	source, target := conveyorTestBelt(vector{2, 2, 0}), conveyorTestBelt(vector{2.5, 2, 0})
	prev, next := conveyorTestBelt(vector{1, 2, 0}), conveyorTestBelt(vector{3.5, 2, 0})
	source.input = prev
	target.output = next
	index := &denseRoutePortIndex{planned: true}
	env := transportEnvironment{densePorts: index, maximum: vector{8, 8, 2}}
	route := &transportRoute{start: source, end: target, to: &transportRow{}}
	check := func(want bool) {
		t.Helper()
		if env.directConveyorPort(route) != want || source.output != nil || target.input != nil {
			t.Fatalf("首尾切向或连接身份异常 %v %v，预期直连 %t", source.a, target.a, want)
		}
	}
	check(true)
	target.a.y = 1.5
	next.a.y = 1.5
	check(false)
	target.a.y = 1.49
	next.a.y = 1.49
	check(false)
	target.a.y = 1.5
	next.a = vector{1.5, 1.5, 0}
	check(false)
	next.a = vector{3.5, 1.5, 0}
	source.input = nil
	check(false)
	index.previous = map[*placed][]*placed{source: {prev}}
	check(false)
	target.a.y, next.a.y = 2, 2
	check(true)
	index.previous[source] = []*placed{prev, conveyorTestBelt(vector{2, 3, 0})}
	check(false)
	index.previous[source] = []*placed{prev}
	target.a = vector{2.125, 2, 0}
	next.a = vector{3, 2, 0}
	check(false)
	target.a = vector{6, 2, 0}
	next.a = vector{7, 2, 0}
	check(false)
	target.a = vector{2.5, 2, 0}
	next.a = vector{3.5, 2, 0}
	check(true)
	index.crossings = &conveyorOccupancy{}
	obstacle := conveyorTestBelt(vector{2.25, 1.5, 0})
	obstacle.output = conveyorTestBelt(vector{2.25, 2.5, 0})
	index.crossings.add(obstacle)
	check(false)
}

// TestConveyorShortOverpass 职责：同层独立穿线可以换成单层小桥。使用：没有平面绕行时比较真实跨层代价；边界：没有可用上层时仍保留同层软回退。
func TestConveyorShortOverpass(t *testing.T) {
	env := transportEnvironment{maximum: vector{3, 0, 1}}
	intent := &conveyorIntent{occupancy: &conveyorOccupancy{}}
	barrier := conveyorTestBelt(vector{1.5, -.5, 0})
	barrier.output = conveyorTestBelt(vector{1.5, .5, 0})
	intent.occupancy.add(barrier)
	goals := []transportDestination{{point: vector{3, 0, 0}}}
	path, index, _ := env.findTransportDestinationPathWithSuffix(t.Context(), vector{}, goals, nil, nil, intent)
	if index != 0 || len(path) != 6 || intent.occupancy.cost(path) != 0 {
		t.Fatalf("遗漏可用跨越 %v", path)
	}
	env.maximum.z = 0
	path, index, _ = env.findTransportDestinationPathWithSuffix(t.Context(), vector{}, goals, nil, nil, intent)
	if index != 0 || len(path) != 4 || intent.occupancy.cost(path) != conveyorCrossCost {
		t.Fatalf("丢失同层回退 %v", path)
	}
}

// TestConveyorCloseApproach 职责：区分净距不足的分层、足够高的通道和真实共同端。使用：实际世界尺度上的坡道；边界：核对跨两个垂向空间桶的情况。
func TestConveyorCloseApproach(t *testing.T) {
	for _, z := range []float64{0, .875} {
		index := &denseRoutePortIndex{}
		c := conveyorOccupancy{geometry: index}
		cross := conveyorTestBelt(vector{1.5, -.5, z})
		cross.output = conveyorTestBelt(vector{1.5, .5, z})
		c.add(cross)
		if c.segment(vector{1, 0, z + .25}, vector{2, 0, z + .25}) != conveyorCloseCost ||
			c.segment(vector{1, 0, z + .5}, vector{2, 0, z + .5}) != 0 ||
			c.segment(vector{1, 0, z + .25}, cross.a) != 0 {
			t.Fatal("分层净距或共享端点判定错误", z)
		}
	}
}

// TestConveyorTangentOverpass 职责：有实际固定带头时，沿两条切向的交点寻找不穿线的跨接。使用：完整检查半层接驳；边界：不移动端口或增添额外的同层交叉。
func TestConveyorTangentOverpass(t *testing.T) {
	src, dst := conveyorTestBelt(vector{1, 4, 0}), conveyorTestBelt(vector{3.25, 3.25, 0})
	src.input = conveyorTestBelt(vector{0, 4, 0})
	dst.output = conveyorTestBelt(vector{3.25, 2.25, 0})
	index := &denseRoutePortIndex{planned: true}
	index.crossings = &conveyorOccupancy{geometry: index}
	block := conveyorTestBelt(vector{2.5, 3.5, 0})
	block.output = conveyorTestBelt(vector{2.5, 4.5, 0})
	index.crossings.add(block)
	env := transportEnvironment{maximum: vector{8, 8, 2}, densePorts: index}
	route := &transportRoute{start: src, end: dst, to: &transportRow{}}
	path := append([]vector{src.a}, env.tryConveyorAisle(route)...)
	if len(path) < 2 || path[len(path)-1] != dst.a || index.crossings.cost(path) != 0 || !env.densePathClear(path, src, dst) || measureConveyorMotion(path).Reversals != 0 {
		t.Fatal("低架接驳未保留实际净距或方向", path)
	}
}

// TestConveyorParallelOffset 职责：分数接头不得借斜线直达。使用：双侧错位和同向切向均需完整净距核验。边界：容许合法抬升，不指定唯一拐点。
func TestConveyorParallelOffset(t *testing.T) {
	for _, side := range []float64{1.5, -1.5} {
		for _, lead := range []float64{.25, .5, 1, 4} {
			start, end := vector{1, 2, 0}, vector{1 + lead, 2 + side, 0}
			source, target := conveyorTestBelt(start), conveyorTestBelt(end)
			source.input = conveyorTestBelt(vector{0, 2, 0})
			target.output = conveyorTestBelt(vector{2 + lead, 2 + side, 0})
			index := &denseRoutePortIndex{planned: true}
			env := &transportEnvironment{maximum: vector{8, 8, 3}, densePorts: index}
			route := &transportRoute{start: source, end: target, from: &transportRow{}, to: &transportRow{}}
			path := append([]vector{start}, env.tryConveyorAisle(route)...)
			if len(path) < 3 || path[len(path)-1] != end || !hubStreetRailTurns(path) || !env.densePathClear(path, source, target) {
				t.Fatalf("错位端口没有合法正交通道 %v → %v %v", start, end, path)
			}
			if path[1].x < start.x || path[len(path)-2].x > end.x {
				t.Fatal("错位接驳方向错误", path)
			}
			for i := 1; i < len(path); i++ {
				a, b := path[i-1], path[i]
				if a.x != b.x && a.y != b.y {
					t.Fatal("错位端口出现斜带", a, b)
				}
			}
		}
	}
}

// TestConveyorFreeEnd 职责：确认内部孤立取放点可选择与默认朝向不同的合法出带方向。使用：同一对端点分别添加物理前驱、后继或边界约束。边界：固定头、合流点、非带设备和严格布局保持原方向。
func TestConveyorFreeEnd(t *testing.T) {
	source, target := conveyorTestBelt(vector{2, 2, 0}), conveyorTestBelt(vector{3, 2, 0})
	index := &denseRoutePortIndex{planned: true, crossings: &conveyorOccupancy{}}
	env := transportEnvironment{maximum: vector{6, 6, 3}, densePorts: index}
	route := &transportRoute{start: source, end: target, from: &transportRow{}, to: &transportRow{}}
	direct := func(want bool) {
		t.Helper()
		got := env.tryConveyorAisle(route)
		if slices.Equal(got, []vector{target.a}) != want {
			t.Fatalf("直连期望 %v，实际路径 %v", want, got)
		}
	}
	direct(true)
	if source.output != nil || target.input != nil || !env.freeConveyorEnd(source) || !env.freeConveyorEnd(target) || env.freeConveyorEnd(&placed{}) {
		t.Fatal("自由端识别或试排修改了连接")
	}
	prev := conveyorTestBelt(vector{3.5, 2, 0})
	source.input = prev
	direct(false)
	source.input = nil
	index.previous = map[*placed][]*placed{source: {prev}}
	direct(false)
	index.previous[source] = append(index.previous[source], conveyorTestBelt(vector{2, 3, 0}))
	if env.freeConveyorEnd(source) {
		t.Fatal("合流点被误当作自由端")
	}
	index.previous = nil
	target.output = conveyorTestBelt(vector{2.5, 2, 0})
	direct(false)
	target.output = nil
	route.to = nil
	direct(false)
	route.to = &transportRow{}
	index.crossings = nil
	direct(false)
}
