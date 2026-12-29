package build

// 文件职责：验证独立双面生产排分栏和同向进出料通道的几何约束。
// 使用：以可手算的包络、错位槽和实物带段复核。边界：不改变生产配方、带速或验收规则。

import (
	"context"
	"testing"
)

// TestStandardPairLayoutCoverage 职责：验证几何布局选择既保护经济单列，也利用多列压低长条高度。
// 使用：覆盖整列、余排和不同高度上限。边界：不得虚设尾排，不允许列间重复交付槽。
func TestStandardPairLayoutCoverage(t *testing.T) {
	p := DefaultLayoutShapePolicy()
	p.UniformStripAspect = 8
	layout := func(n int, limit float64, policy *LayoutShapePolicy) (standardPairGrid, bool) {
		return (standardPairStrip{n: n, width: 11.25, height: float64(7*n) - .07, step: 7, block: 7, capacity: 161}).layout(limit, policy)
	}
	if _, ok := layout(15, 42, &p); ok {
		t.Fatal("可接受的连续单列被替换")
	}
	if _, ok := layout(43, 42, &p); ok {
		t.Fatal("实际高度少于交付口数")
	}
	if _, ok := layout(43, 81, nil); ok {
		t.Fatal("没有几何策略仍然分栏")
	}
	for n := 18; n <= 72; n++ {
		g, ok := layout(n, 100, &p)
		if !ok {
			t.Fatalf("%d 个完整工艺行没有合法分栏", n)
		}
		used := map[int]bool{}
		for i := 0; i < n; i++ {
			x, y := g.offset(i)
			if x < 0 || x%g.pitch != 0 || x/g.pitch >= g.columns || y < 0 || y+7 > 100 || used[y] {
				t.Fatalf("%d 行在第 %d 排有无效落位 (%d,%d)", n, i, x, y)
			}
			used[y] = true
		}
	}
}

// TestStandardPairRailClearance 职责：验证地面直带、实物障碍及限高后备选择。
// 使用：同一条待接带先后经过空场、已有交叉带和无跨越高度的场地。边界：只读试排不能提前提交建筑连接。
func TestStandardPairRailClearance(t *testing.T) {
	index := &denseRoutePortIndex{strictBelts: true, boundary: &denseBoundaryLayout{maximumX: 1, minimumY: 0, maximumY: 6}, beltEdges: map[[2]*placed]bool{}, beltCells: map[[3]int][]int{}}
	env := &transportEnvironment{maximum: vector{20, 6, 4}, densePorts: index}
	row := &transportRow{line: &line{standardCompactPaired: true}}
	src, dst := conveyorTestBelt(vector{18, 3, 0}), conveyorTestBelt(vector{0, 3, 0})
	r := &transportRoute{from: row, start: src, end: dst}
	clear := env.tryParallelProductionRail(r)
	if len(clear) == 0 || clear[len(clear)-1] != dst.a {
		t.Fatal("没有复用真实末端")
	}
	for _, p := range clear {
		if p.z != 0 || p.y != 3 {
			t.Fatal("空场出现多余折线或抬升", clear)
		}
	}
	cross := conveyorTestBelt(vector{9, 2.5, 0})
	cross.output = conveyorTestBelt(vector{9, 3.5, 0})
	index.addBeltSpan(cross)
	if env.densePathClear(append([]vector{src.a}, clear...), src, dst) {
		t.Fatal("未识别新增交叉带")
	}
	bridge := env.tryParallelProductionRail(r)
	if len(bridge) == 0 || !env.densePathClear(append([]vector{src.a}, bridge...), src, dst) {
		t.Fatal("没有找到独立跨越路径", bridge)
	}
	last := src.a
	for _, p := range bridge {
		if p.x >= last.x || p.y != 3 {
			t.Fatal("跨越路线折返", bridge)
		}
		last = p
	}
	env.maximum.z = 0
	if got := env.tryParallelProductionRail(r); len(got) > 0 || src.output != nil || dst.input != nil {
		t.Fatal("限高后仍穿越带段或试排污染了原图", got)
	}
}

// TestStandardPairRailIdentity 职责：验证同向供料不会借用混合路径、旋转机排和边界外的权限。
// 使用：先接入分数坐标，再改变源宿身份。边界：保持原始分流身份和输入方向。
func TestStandardPairRailIdentity(t *testing.T) {
	env := &transportEnvironment{maximum: vector{20, 8, 4}, densePorts: &denseRoutePortIndex{strictBelts: true, boundary: &denseBoundaryLayout{maximumX: 1, maximumY: 8}}}
	src, dst := conveyorTestBelt(vector{2, 2, 2}), conveyorTestBelt(vector{16, 2.5, 0})
	row := &transportRow{line: &line{standardCompactPaired: true}}
	route := &transportRoute{start: src, end: dst, to: row}
	path := env.tryParallelProductionRail(route)
	if len(path) == 0 || path[len(path)-1] != dst.a || !env.densePathClear(append([]vector{src.a}, path...), src, dst) {
		t.Fatal("分数供料口接入失败", path)
	}
	row.quarterTurns = 1
	if got := env.tryParallelProductionRail(route); len(got) > 0 {
		t.Fatal("错误接受旋转生产排")
	}
	row.quarterTurns = 0
	route.from = &transportRow{line: &line{standardCompactPaired: true}}
	if got := env.tryParallelProductionRail(route); len(got) > 0 {
		t.Fatal("错误接受跨行供料")
	}
	route.from = nil
	env.densePorts.strictBelts = false
	if got := env.tryParallelProductionRail(route); len(got) > 0 {
		t.Fatal("错误接受密铺通路")
	}
}

// TestStandardPairLayoutGuard 职责：验证分栏入口拒绝缺少实物供需证明的独立单元。使用：普通装箱的保护分支。边界：不依赖日志或外部表格。
func TestStandardPairLayoutGuard(t *testing.T) {
	ctx := ProductionPackingOptions{StandardPairedRows: true}.apply(context.Background())
	b := &builder{policy: &assemblyPolicy{mode: 1, density: densityStandard}}
	units := make([]denseSpatialUnit, 30)
	if used, err := b.placeStandardPairColumns(ctx, units, make([]standardPairTrial, len(units)), 80, &SurfaceLayout{Mode: "autoTropic", GridSegment: 200}); used || err != nil || b.standardPairColumns {
		t.Fatal("缺失端口仍激活分栏", err)
	}
}

// TestStandardPairInterlockingHeight 职责：保护实体可交错的宽机排。使用：比较真实八格步距与单行十格包络。边界：保留单区内可用长条，超出后才尝试分栏。
func TestStandardPairInterlockingHeight(t *testing.T) {
	p := DefaultLayoutShapePolicy()
	p.UniformStripAspect = 8
	a := standardPairStrip{n: 19, width: 18.25, height: 153.09, step: 8, block: 10, capacity: 161}
	if _, ok := a.layout(62, &p); ok {
		t.Fatal("单个包络累计会误判，实际可交错单列必须保留")
	}
	a.n, a.height = 20, 161.09
	if _, ok := a.layout(65, &p); !ok {
		t.Fatal("未识别连续纬带容量溢出")
	}
	a.n, a.height = 24, 193.09
	g, ok := a.layout(70, &p)
	if !ok || g.columns != 3 {
		t.Fatal("未按真实步距调整出货错位", g)
	}
	_, y := g.offset(23)
	if y+a.block > 70 {
		t.Fatal("超过装箱预算", g)
	}
}

// TestStandardPairDeliveryOrder 职责：验证共用交付带的真实成员按同一高度附近的出货槽落位。
// 使用：覆盖尾列不足整列和合流组跨越列界。边界：不得增删路线、改写交付成员或占用空槽。
func TestStandardPairDeliveryOrder(t *testing.T) {
	grid := standardPairGrid{columns: 3, rows: 7, pitch: 15, step: 7, spread: 7}
	rows := make([]transportRow, 20)
	routes := make([]transportRoute, len(rows))
	var groups []*mode1DeliveryGroup
	for i := range rows {
		routes[i].from = &rows[i]
		if i%2 == 0 {
			groups = append(groups, &mode1DeliveryGroup{})
		}
		g := groups[i/2]
		g.members = append(g.members, &routes[i])
	}
	positions := grid.byDeliveryOrder(groups, len(rows))
	used := map[int]bool{}
	prior := -1
	for i := range rows {
		slot, ok := positions[&rows[i]]
		if !ok || slot < 0 || slot >= len(rows) || used[slot] || groups[i/2].members[i%2] != &routes[i] {
			t.Fatal("合流组成员身份或实际行数不一致", i, slot)
		}
		used[slot] = true
		_, y := grid.offset(slot)
		if y <= prior || i%2 == 1 && y-prior > grid.step {
			t.Fatal("实际合流接头没有落在邻近高度", i, prior, y)
		}
		prior = y
	}
	if grid.byDeliveryOrder(groups, len(groups)) != nil {
		t.Fatal("没有合流仍然重排")
	}
}

// TestStandardPairFractionalLimit 职责：核实原列与新列的实际高度预算。
// 使用：测试接头分配的最后整列。边界：不得把末列剩余空间用作额外的交付槽。
func TestStandardPairFractionalLimit(t *testing.T) {
	p := DefaultLayoutShapePolicy()
	s := standardPairStrip{n: 43, width: 11.25, height: 300.93, step: 7, block: 7, capacity: 161}
	for _, limit := range []float64{68.2, 77.9, 79, 80, 80.5, 100} {
		grid, ok := s.layout(limit, &p)
		if !ok {
			continue
		}
		last := 0
		for i := 0; i < s.n; i++ {
			_, y := grid.offset(i)
			last = max(last, y+s.block)
		}
		if float64(last) > limit {
			t.Fatal("实际占位超出给定预算", last, limit)
		}
	}
}
