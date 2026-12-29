package build

// 文件职责：覆盖分数端口的转入方式和入厂短弯的自距。
// 使用：从四个可能的入口方向检查真实点列。边界：入口规则不能泄露到普通密铺区，主干仍走整数格。
import "testing"

// TestGradeLaneGrid 职责：保证分数带头沿指定方向接入整格，而不是斜跳或垂直提升。
// 使用：整格、半层和四分之一层的偏移。边界：轴向每一段都必须获得净空许可，不得超出探测高度或改变原带。
func TestGradeLaneGrid(t *testing.T) {
	env := &transportEnvironment{disableVerticalBelts: true}
	for _, dir := range gradeNeighborOffsets[:4] {
		for _, z := range []float64{0, .25, .5} {
			p := vector{-1.32, 3.25, z}
			start := []vector{p}
			exits := 0
			space := densePortalWorkspace{}
			space.begin()
			env.reachGradeLane(start, dir, 1.5, func(full []vector, to vector) bool {
				a := full[len(full)-1]
				return (a.x == to.x || a.y == to.y) && conveyorGradeOK(a, to)
			}, space.extend, func(prefix []vector, spent float64, end vector) {
				last := prefix[len(prefix)-1]
				if !env.routeGridPoint(end) || end.z > 1.5 || end.x != last.x && end.y != last.y {
					t.Fatal("出口未对轴或越界", prefix, end)
				}
				if !conveyorGradeOK(last, end) || last == end {
					return
				}
				if spent <= 0 || prefix[0] != p || len(prefix) > 3 {
					t.Fatal("前缀超出相邻两条格线", prefix, spent)
				}
				for j := 1; j < len(prefix); j++ {
					a, b := prefix[j-1], prefix[j]
					if (b.x-a.x)*dir.x+(b.y-a.y)*dir.y <= 0 || b.z < a.z || !conveyorGradeOK(a, b) {
						t.Fatal("前缀折回或超坡", prefix)
					}
				}
				exits++
			})
			if exits == 0 || start[0] != p {
				t.Fatal("无出口或动了带头", dir, z)
			}
			env.reachGradeLane(start, dir, 1.5, func([]vector, vector) bool { return false }, space.extend, func([]vector, float64, vector) { t.Fatal("越过被挡的接头") })
		}
	}
}

// TestGradeLaneSelfClearance 职责：在选路时识别短弯两侧不相邻的带段相距不足。
// 使用：保留带头的半层落坡点，分别试短折与有净距的折角。边界：共端相邻边不参与，离开边界的部分按厂内规则。
func TestGradeLaneSelfClearance(t *testing.T) {
	for _, gap := range []float64{.26, .5} {
		points := []vector{{-.25, 4 - gap, 1}, {-1, 4 - gap, .63}, {-1, 4, .5}, {-2, 4, 0}}
		for _, n := range []int{4, 30} {
			idx := newDenseRouteSelfIndex(n)
			for _, p := range points {
				if !idx.addClear(denseRouteWorld(p)) {
					t.Fatal("本例节点应留足空间")
				}
			}
			if idx.boundaryLegClear([]int{1, 2}) != (gap > .3) {
				t.Fatal("短折自距判定错误", gap)
			}
			if !idx.boundaryLegClear([]int{2}) {
				t.Fatal("误伤相邻接头")
			}
		}
		for _, guard := range []bool{true, false} {
			ports := &denseRoutePortIndex{disableVerticalBelts: true}
			ports.edges.acquire()
			if guard {
				ports.boundary = &denseBoundaryLayout{minimumX: -3, maximumX: -.5, levelLimitX: -1.5, minimumY: -8, maximumY: 8}
			}
			env := &transportEnvironment{densePorts: ports, disableVerticalBelts: true, minimum: vector{-3, -8, 0}, maximum: vector{4, 8, 8}}
			a, b := conveyorTestBelt(points[0]), conveyorTestBelt(points[3])
			got := env.densePathClear(points, a, b)
			ports.edges.release()
			if got != (!guard || gap > .3) {
				t.Fatalf("边界=%v 轴距=%v 得到=%v", guard, gap, got)
			}
		}
	}
}

// TestGradeSupplyOrdering 职责：验证受限大厂与普通接口的接入顺序，等高原料的相对位置必须稳定。
// 使用：在相同槽位和同一机器连接下切换供料优先。边界：没有边界计划的图不调整顺序。
func TestGradeSupplyOrdering(t *testing.T) {
	row := new(transportRow)
	machine := &transportRoute{from: row, to: row}
	output := &transportRoute{from: row}
	low := &transportRoute{to: row, routingEntry: conveyorTestBelt(vector{})}
	high := &transportRoute{to: row, routingEntry: conveyorTestBelt(vector{z: 4})}
	first := &transportRoute{to: row, routingEntry: conveyorTestBelt(vector{z: 2})}
	next := &transportRoute{to: row, routingEntry: conveyorTestBelt(vector{z: 2})}
	original := []*transportRoute{high, output, first, machine, next, low}
	border := &denseBoundaryLayout{staggerInputs: true}
	for _, tc := range []struct {
		plan   *denseBoundaryLayout
		supply bool
		want   []*transportRoute
	}{
		{nil, true, original},
		{border, false, []*transportRoute{machine, low, first, next, high, output}},
		{border, true, []*transportRoute{low, first, next, high, machine, output}},
	} {
		b := builder{denseBoundary: tc.plan}
		got := append([]*transportRoute(nil), original...)
		b.orderDenseBoundaryRoutes(got, tc.supply)
		for i, x := range tc.want {
			if got[i] != x {
				t.Errorf("边界=%v 供料优先=%v 第 %d 条顺序错误", tc.plan != nil, tc.supply, i)
			}
		}
	}
}
