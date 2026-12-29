package build

// 文件职责：覆盖限坡整排候选的单入口软占位与使用完后的缓存失效。
// 使用：相同闭格中并存真实带段和计划接线。边界：只核对物理接触代价，不增加硬规则。

import "testing"

// TestGradePendingJoin 职责：确认虚拟端头不阻塞自己的接入。
// 使用：比较独立端口、共用端口和普通候选。边界：撤销预留不得漏掉后来提交的另一段实际连带。
func TestGradePendingJoin(t *testing.T) {
	for _, real := range []bool{false, true} {
		c := &conveyorOccupancy{bins: make(map[[3]int]*conveyorJunction)}
		index := &denseRoutePortIndex{boundary: &denseBoundaryLayout{}, crossings: c}
		env := &transportEnvironment{disableVerticalBelts: true, densePorts: index}
		source, target := conveyorTestBelt(vector{.5, 4, 1}), conveyorTestBelt(vector{3.5, 1.5, 0})
		target.output = conveyorTestBelt(vector{4.5, 1.5, 0})
		route := &transportRoute{start: source, end: target, to: &transportRow{}}
		if env.reserveGradeJoins([]*transportRoute{route}) != nil {
			t.Fatal("常规候选误登记")
		}
		index.boundary.capacityGrid = true
		if env.reserveGradeJoins([]*transportRoute{route, route}) != nil {
			t.Fatal("共用端口误登记")
		}
		pending := env.reserveGradeJoins([]*transportRoute{route})
		if len(pending) != 1 {
			t.Fatal("独占端口漏登记")
		}
		a, b := vector{3, 1, 0}, vector{3, 2, 0}
		if c.gridCost(a, b, 1) != conveyorCrossCost || c.segment(a, b) != conveyorCrossCost {
			t.Fatal("未来入料端未被计入成本")
		}
		want := 0.
		if real {
			c.register(conveyorLine(vector{2.5, 1.2, 0}, vector{3.5, 1.2, 0}))
			want = conveyorCrossCost
			if c.gridCost(a, b, 1) != want {
				t.Fatal("后来登记的真实带未生效")
			}
		}
		c.releaseJoin(pending[route])
		if c.gridCost(a, b, 1) != want || c.segment(a, b) != want {
			t.Fatal("旧接头缓存残留或真实带丢失")
		}
	}
}
