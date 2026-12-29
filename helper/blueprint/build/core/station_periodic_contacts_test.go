package build

// 文件职责：复核周期接驳的首末段登记、占位、简化与同高相交保护。
// 使用：构造独立端口和已连通的带段；边界：不依赖成品编号、整图候选顺序或具体工厂总数。

import "testing"

// TestPeriodicConnectedOccupancy 职责：检查增量接线不漏首末带段。使用：先准备固定带口，再覆盖无和有中间节点的两种接法；边界：只查真实连接与已登记方向。
func TestPeriodicConnectedOccupancy(t *testing.T) {
	for _, width := range []float64{1, 5} {
		start, end := conveyorTestBelt(vector{}), conveyorTestBelt(vector{x: width})
		b := &builder{all: []*placed{start, end}}
		b.setting.BeltLv = 1
		index := &denseRoutePortIndex{nodes: map[[3]int][]*placed{}, registered: map[*placed]bool{}, crossings: &conveyorOccupancy{}}
		index.addNode(start)
		index.addNode(end)
		env := &transportEnvironment{maximum: vector{x: width}, densePorts: index, blocked: map[vector]bool{}, compactSteps: periodicBeltSteps()}
		net := &periodicNetwork{stops: [][2]*placed{{start, start}, {end, end}}}
		if err := b.connectPeriodicNetwork(t.Context(), env, net); err != nil {
			t.Fatal(err)
		}
		count := 0
		for p := start; p != end; p = p.output {
			if p == nil || count >= len(b.all) || !index.crossings.edges[[2]*placed{p, p.output}] {
				t.Fatalf("首末或内部带段缺失，宽度 %g，第 %d 段", width, count)
			}
			count++
		}
		if len(index.crossings.lines) != count || count != len(b.all)-1 {
			t.Fatalf("登记了与实物无关的带段，宽度 %g", width)
		}
	}
}

// TestPeriodicSeamBridge 职责：确保同一跨层通道在初选和接缝重采样时均不被压回交叉带。使用：对照无障碍的同层直连；边界：对合法分层及没有可用上层的软退路分别验证。
func TestPeriodicSeamBridge(t *testing.T) {
	start, end := conveyorTestBelt(vector{}), conveyorTestBelt(vector{x: 3})
	barrier := conveyorTestBelt(vector{1.5, -.75, 0})
	barrier.output = conveyorTestBelt(vector{1.5, .75, 0})
	index := &denseRoutePortIndex{crossings: &conveyorOccupancy{}}
	env := &transportEnvironment{maximum: vector{3, 0, 1}, densePorts: index, blocked: map[vector]bool{}, compactSteps: periodicBeltSteps()}
	path := func() []vector {
		path, _ := env.findTransportPath(t.Context(), start.a, end.a, start, end, false)
		if len(path) < 2 || path[0] != start.a || path[len(path)-1] != end.a {
			t.Fatalf("断路 %v", path)
		}
		return path
	}
	direct := path()
	index.crossings.add(barrier)
	if index.crossings.cost(direct) != conveyorCrossCost {
		t.Fatalf("无障碍对照未取平面直线 %v", direct)
	}
	across := path()
	if index.crossings.cost(across) != 0 {
		t.Fatalf("遗漏无交叉的抬升通道 %v", across)
	}
	bridge := []vector{start.a, {0, 0, 1}, {1, 0, 1}, {2, 0, 1}, {3, 0, 1}, end.a}
	short := simplifyPeriodicSeamPath(t.Context(), env, bridge, start, end)
	if index.crossings.cost(short) != 0 || !env.densePathClear(short, start, end) {
		t.Fatalf("简化压回同层或破坏原有净空 %v", short)
	}
	env.maximum.z = 0
	if index.crossings.cost(path()) != conveyorCrossCost {
		t.Fatal("单层密铺软退路丢失")
	}
}

// TestPeriodicContactCost 职责：验证单位步闭格快查与通用三维线段口径一致。使用：遍历周期工厂的所有水平和升降步，覆盖反向、负坐标、边界和非整数回退；边界：仅比较真实共点，不累计近距软代价。
func TestPeriodicContactCost(t *testing.T) {
	index := &denseRoutePortIndex{}
	index.crossings = &conveyorOccupancy{geometry: index}
	c := index.crossings
	for _, obstacle := range [][2]vector{
		{{-.5, -.75, 0}, {-.5, .75, 0}},
		{{-1, 0, 0}, {0, 0, 1}},
		{{.5, 0, 1}, {1.5, 0, 1}},
		{{0, -.5, .5}, {0, .5, .5}},
	} {
		p := conveyorTestBelt(obstacle[0])
		p.output = conveyorTestBelt(obstacle[1])
		c.add(p)
	}
	for _, a := range []vector{{}, {-1, 0, 0}, {0, 0, 1}, {0, .25, 1}, {.5, .25, 0}} {
		for _, delta := range periodicBeltSteps() {
			b := vector{a.x + delta.x, a.y + delta.y, a.z + delta.z}
			want := c.segment(a, b)
			if want < conveyorCrossCost {
				want = 0
			}
			if got := c.periodicContactCost(a, b); got != want || c.periodicContactCost(b, a) != want {
				t.Fatalf("闭格与带段不一致，%v→%v，实际 %g，应为 %g", a, b, got, want)
			}
		}
	}
}

// TestPeriodicContactColumn 职责：确认独立带段穿过升降柱时改从侧面接入。使用：端点距离均合格，只有真实段相交；边界：不把带端共同连接或不同高度的投影当作穿越。
func TestPeriodicContactColumn(t *testing.T) {
	start, end := conveyorTestBelt(vector{}), conveyorTestBelt(vector{z: 1})
	cross := conveyorTestBelt(vector{0, -.75, .5})
	cross.output = conveyorTestBelt(vector{0, .75, .5})
	index := &denseRoutePortIndex{crossings: &conveyorOccupancy{}}
	index.crossings.add(cross)
	env := &transportEnvironment{maximum: vector{1, 0, 1}, densePorts: index, compactSteps: periodicBeltSteps()}
	if !index.crossings.periodicIntersects([]vector{start.a, end.a}) {
		t.Fatal("遗漏柱交")
	}
	path, _ := env.findTransportPath(t.Context(), start.a, end.a, start, end, false)
	if len(path) < 3 || path[0] != start.a || path[len(path)-1] != end.a || index.crossings.periodicIntersects(path) {
		t.Fatalf("未使用可通行的侧接 %v", path)
	}
}
