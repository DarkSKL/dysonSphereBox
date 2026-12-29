package build

// 文件职责：验证技术限制在真实线路、网格和候选验收中的一致性。
// 使用：覆盖启用、关闭、取消、复用缓存和分数端头。
// 边界：几何规则单测不代替实际工厂的生产核验。

import (
	"DysonSphereBox/helper/blueprint"
	"context"
	"errors"
	"math"
	"slices"
	"testing"
)

// TestConveyorGradeMotion 职责：验证两种邻域及每一步的成本转移。使用：切换科技和精确来向时。
// 边界：共享表只读，分数接头另外注册，不能用垂直动作代替坡道动作。
func TestConveyorGradeMotion(t *testing.T) {
	var states conveyorStates
	for _, limited := range []bool{false, true, false} {
		env := &transportEnvironment{disableVerticalBelts: limited}
		moves := env.conveyorRouteSteps()
		if limited && len(moves) != 12 || !limited && !slices.Equal(moves, transportNeighborOffsets[:]) {
			t.Fatalf("邻域错误 %v", moves)
		}
		var keys = map[uint32]bool{}
		for i, d := range moves {
			k := env.probeKey(vector{}, d)
			if keys[k] || k == 0 {
				t.Fatal("重复的反向探测键", d)
			}
			keys[k] = true
			if !slices.Contains(moves, vector{-d.x, -d.y, -d.z}) {
				t.Fatal("缺少反向边", d)
			}
			if !env.gradeOK(vector{}, d) || limited && (math.Abs(d.x)+math.Abs(d.y) != 1 || math.Abs(d.z) > .5) {
				t.Fatal("不允许的邻边", d)
			}
			j := i
			if limited && i >= 4 {
				j += 2
			}
			for _, last := range []vector{{.7, 0, 0}, {0, -.8, -.3}, {1, 0, .5}, {-1, 0, -.5}, {0, 1, 0}} {
				var b conveyorBearing
				b.advance(vector{}, last, nil)
				next := states.move(states.register(b), j)
				want := b.advance(vector{}, d, nil)
				if int(next.eighths) != want || states.position(next.next).bearing != b {
					t.Fatalf("走向表和连续代价不同 %v+%v", last, d)
				}
			}
		}
	}
}

// TestConveyorGradeGrid 职责：保护半层页表及超大图后备索引。使用：同一坐标上有连续标高、重复切换时。
// 边界：最高层不能截断为六位，分数横纵坐标保留完整键。
func TestConveyorGradeGrid(t *testing.T) {
	var idx transportSearchIndex
	for _, size := range []float64{7, 1 << 11, 7} {
		low, high := vector{-1, -1, 0}, vector{size, size, transportMaxHeight}
		idx.resetGrid(vector{0, 0, .5}, low, high, true)
		if size == 7 && idx.pages == nil || size > 100 && idx.general == nil {
			t.Fatalf("索引尺寸不符 %g", size)
		}
		var nodes [2*transportMaxHeight + 1]transportPathNode
		for i := range nodes {
			v := vector{1, 2, float64(i) * .5}
			old, slot := idx.lookup(v)
			if old != nil {
				t.Fatal("不同高度合并", v)
			}
			idx.store(v, slot, &nodes[i])
		}
		for i := range nodes {
			if p, _ := idx.lookup(vector{1, 2, float64(i) * .5}); p != &nodes[i] {
				t.Fatal("高度索引互相覆盖", i)
			}
		}
		idx.resetGrid(vector{}, low, high, true)
		if p, _ := idx.lookup(vector{1, 2, .5}); p != nil {
			t.Fatal("复用页读到上次的缓坡")
		}
		idx.reset(vector{}, low, high)
		if idx.halfLevels {
			t.Fatal("普通路线继承了半层标志")
		}
		idx.resetGrid(vector{.25, 1, .5}, low, high, true)
		if idx.general == nil {
			t.Fatal("分数端头被截断到整格")
		}
	}
}

// TestConveyorGradeCache 职责：用全桶逐段判断交叉核对闭格邻边缓存。使用：有无米制净空两种索引。
// 边界：同一角的两条对向斜坡、半层平段和整层平段都要区分，增量登记后旧代价失效。
func TestConveyorGradeCache(t *testing.T) {
	for _, index := range []*denseRoutePortIndex{nil, {}} {
		c := conveyorOccupancy{bins: map[[3]int]*conveyorJunction{}, geometry: index}
		for j := 0; j < 29; j++ {
			x, y := float64(j%7-3)/3, float64(j%5-2)/2
			z := float64(j%9) / 4
			u, v := vector{x, y, z}, vector{x + .75, y, z + .3}
			if j%2 == 0 {
				v = vector{x, y + 1, z - .5}
			}
			c.register(conveyorLine(u, v))
			for _, p := range []vector{{0, 0, 0}, {-1, 0, .5}, {0, 0, .5}, {0, 0, 1}, {1, -1, 1.5}, {-1, -1, 2}, {0, -1, 3}} {
				for d, delta := range gradeNeighborOffsets {
					q := vector{p.x + delta.x, p.y + delta.y, p.z + delta.z}
					if q.z < 0 {
						continue
					}
					got, want := c.gradeStep(p, q, d), c.segment(p, q)
					if got != want || c.gradeStep(q, p, d^2) != want || c.segment(q, p) != want {
						t.Fatalf("占位缓存 %d: %v→%v 为 %v，应为 %v", j, p, q, got, want)
					}
					if p.z == q.z && p.z == math.Trunc(p.z) && c.step(p, q, d, true) != want {
						t.Fatal("污染了原整层缓存")
					}
				}
			}
		}
	}
}

// TestConveyorGradeOccupancy 职责：确保既有半层节点阻止独立线路借位。使用：整数核心和原生极区均走同一判定。
// 边界：未启用时不创建半层格，启用后半格不能误占整个相邻高度。
func TestConveyorGradeOccupancy(t *testing.T) {
	for _, frame := range []*densePolarFrame{nil, {start: 3, height: 10, segments: 200, latitudeStep: 2 * math.Pi / 1000, longitudeStep: 2 * math.Pi / 1000}} {
		p := vector{1, 3, .5}
		env := &transportEnvironment{blocked: map[vector]bool{}, disableVerticalBelts: true}
		ports := denseRoutePortIndex{polarFrame: frame}
		ports.blockNode(env.blocked, p)
		if env.blocked[p] {
			t.Fatal("未启用的网格写入半层障碍")
		}
		ports.disableVerticalBelts = true
		ports.blockNode(env.blocked, p)
		if !env.blockedLevel(p) || env.blocked[beltCell(p)] || env.blocked[vector{1, 3, 0}] {
			t.Fatal("半层真实净距未被独立保留", env.blocked)
		}
	}
}

// TestConveyorGradeRoute 职责：确认正反向路线实际沿主轴升降，接口无法展开时保留失败。
// 使用：单、多终点与共用格网；边界：起终点投影相同必须绕行，不能原地拔高或用一节斜带跳到目标。
func TestConveyorGradeRoute(t *testing.T) {
	ctx := t.Context()
	env := &transportEnvironment{minimum: vector{-2, -2, 0}, maximum: vector{6, 6, 4}, disableVerticalBelts: true, blocked: map[vector]bool{}}
	check := func(path []vector, a, b vector) {
		t.Helper()
		if len(path) < 2 || path[0] != a || path[len(path)-1] != b {
			t.Fatalf("不完整的坡道 %v→%v %v", a, b, path)
		}
		for i := 1; i < len(path); i++ {
			p, q := path[i-1], path[i]
			if math.Abs(p.x-q.x)+math.Abs(p.y-q.y) != 1 || p.x != q.x && p.y != q.y || math.Abs(q.z-p.z) > .5 || env.blockedLevel(q) {
				t.Fatalf("未按轴向缓坡避开占位 %v", path)
			}
			if i > 1 && path[i-2].x == q.x && path[i-2].y == q.y {
				t.Fatal("坡道沿原线直接反走", path)
			}
		}
	}
	for _, v := range [][2]vector{{{}, {2, 0, 1}}, {{2, 0, 1}, {}}, {{0, 1, 0}, {0, 1, 2}}, {{3, 3, .5}, {1, 1, 1.5}}} {
		p, q := v[0], v[1]
		path, _ := env.findTransportPath(ctx, p, q, nil, nil, false)
		check(path, p, q)
		g := []transportDestination{{point: q}}
		path, _, _ = env.findTransportDestinationPathWithSuffix(ctx, p, g, nil, nil, &conveyorIntent{})
		check(path, p, q)
	}
	env.blocked[vector{1, 0, .5}] = true
	path, _, _ := env.findTransportDestinationPathWithSuffix(ctx, vector{}, []transportDestination{{point: vector{2, 0, 1}}}, nil, nil, &conveyorIntent{})
	check(path, vector{}, vector{2, 0, 1})
	env.minimum = vector{}
	env.maximum = vector{0, 0, 2}
	for _, limited := range []bool{true, false} {
		env.disableVerticalBelts = limited
		path, _, _ = env.findTransportDestinationPathWithSuffix(ctx, vector{}, []transportDestination{{point: vector{0, 0, 1}}}, nil, nil, &conveyorIntent{})
		if limited != (len(path) == 0) {
			t.Fatal("狭孔错误地允许或拒绝竖直带", limited, path)
		}
	}
}

// TestBeltGradeWorld 职责：验证实际端点投影、起点法向和科技切换。使用：平面与正负纬格、反向、缓存、取消。
// 边界：平面等于上限放行，球面为经度舍入留出余量，塔接口和分拣器不受带间坡度约束，非零水平位移也可能过陡。
func TestBeltGradeWorld(t *testing.T) {
	if !surfaceGradeOK(vector{}, vector{4, 3, 0}, true) || surfaceGradeOK(vector{}, vector{4, 3.00001, 0}, true) || surfaceGradeOK(vector{}, vector{}, true) {
		t.Fatal("坡度阈值不符合边界约定")
	}
	a, b := vector{200, 0, 0}, vector{200.6, .801, 0}
	if surfaceGradeOK(vector{200, 0, 0}, vector{200 + .59998, math.Sqrt(1 - .59998*.59998), 0}, false) {
		t.Fatal("球面坡度没有给经度舍入保留余量")
	}
	if !surfaceGradeOK(a, b, false) || surfaceGradeOK(b, a, false) {
		t.Fatal("有向法线没有使用出货端")
	}
	for _, e := range []*surfaceEncoding{newPlanarRuleEncoding(), {plan: &SurfacePlan{GridSegment: 200, AnchorLatitudeGrid: 29}, areas: []blueprint.Area{{ParentIndex: -1, AreaSegments: 200}}}, {plan: &SurfacePlan{GridSegment: 200, AnchorLatitudeGrid: -35}, areas: []blueprint.Area{{ParentIndex: -1, AreaSegments: 200}}}} {
		for _, tc := range []struct {
			x, z float32
			item int16
			ok   bool
		}{{0, 1, 2001, false}, {1, 1, 2002, false}, {1, .5, 2003, true}, {1, 0, 2002, true}, {0, 1, 2103, true}, {0, 1, 2011, true}} {
			for _, reverse := range []bool{false, true} {
				dest := blueprint.Point{X: tc.x, Z: tc.z}
				records := []blueprint.Building{{Index: 0, ItemID: 2001, InputObjIdx: -1, OutputObjIdx: 1}, {Index: 1, ItemID: tc.item, InputObjIdx: 0, OutputObjIdx: -1, LocalOffset: dest, LocalOffset2: dest}}
				if reverse {
					records[0].LocalOffset, records[1].LocalOffset = dest, blueprint.Point{}
				}
				restore, err := e.beginPositionSnapshot(records)
				if err != nil {
					t.Fatal(err)
				}
				for _, limited := range []bool{false, true, false} {
					err = e.validateBeltConnections(t.Context(), records, limited)
					var fail *blueprint.Error
					if (err == nil) != (!limited || tc.ok) || err != nil && (!errors.As(err, &fail) || fail.Code != "GEN_E_SURFACE_ROUTING") {
						t.Fatalf("坡度规则 %+v 反向=%v 限制=%v 得到 %v", tc, reverse, limited, err)
					}
				}
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				if err = e.validateBeltConnections(ctx, records, true); err == nil {
					t.Fatal("取消后仍通过坡度检查")
				}
				restore()
			}
		}
	}
}

// TestConveyorGradeRegistration 职责：在工厂接线、短轨及塔口登记半层实体。
// 使用：固定机排、追加新带与独立塔区复用同一登记规则。边界：关掉限制时沿用整层格，独立坡道不能锁住上层。
func TestConveyorGradeRegistration(t *testing.T) {
	for _, limited := range []bool{false, true} {
		for _, index := range []*denseRoutePortIndex{nil, {disableVerticalBelts: limited}} {
			env := transportEnvironment{disableVerticalBelts: limited, blocked: map[vector]bool{}, densePorts: index}
			p := vector{2, 3, .5}
			env.blockDenseBeltNode(p)
			if env.blocked[p] != limited || env.blocked[beltCell(p)] || env.blocked[vector{2, 3, 0}] {
				t.Fatal("非整数层占位漂移", env.blocked)
			}
			env.blockDenseBeltNode(vector{2, 3, 1})
			if !env.blocked[beltCell(p)] {
				t.Fatal("遗漏整层既有节点")
			}
		}
	}
}
