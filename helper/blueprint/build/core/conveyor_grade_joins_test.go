package build

// 文件职责：验证坡道与地面短接头的预留、合流和输入数上限。
// 使用：独立构造正交带头和已有尾链。边界：不用特定物料号、配方或成图序号来触发布线分支。

import "testing"

// TestConveyorGradeShortPair 职责：复核独占的真实外供接头、共用端口、地面和上跨净空。
// 使用：原计划与方向规划共用实物角度判定。边界：不得把原先的短接偏好强制扩展到其他模式。
func TestConveyorGradeShortPair(t *testing.T) {
	for _, planned := range []bool{false, true} {
		src, dst := conveyorTestBelt(vector{1, 2, 0}), conveyorTestBelt(vector{2, 2, 0})
		src.input, dst.output = conveyorTestBelt(vector{0, 2, 0}), conveyorTestBelt(vector{3, 2, 0})
		route := &transportRoute{start: src, end: dst, to: &transportRow{}}
		index := &denseRoutePortIndex{planned: planned}
		index.crossings = &conveyorOccupancy{geometry: index}
		env := transportEnvironment{maximum: vector{5, 5, 2}, disableVerticalBelts: true, densePorts: index}
		if env.directConveyorPort(route) != planned {
			t.Fatal("直连策略发生变化", planned)
		}
		env.reserveGradeJoins([]*transportRoute{route, route})
		if len(env.reservedSpans) != 0 {
			t.Fatal("共用入口被独占")
		}
		env.reserveGradeJoins([]*transportRoute{route})
		if len(env.reservedSpans) != 1 || !env.reservedSpanClear(src.a, dst.a, src, dst) || env.reservedSpanClear(vector{1.5, 1.5, 0}, vector{1.5, 2.5, 0}, nil, nil) || !env.reservedSpanClear(vector{1.5, 1.5, .5}, vector{1.5, 2.5, .5}, nil, nil) {
			t.Fatal("短接段保护或上跨关系错误", planned)
		}
	}
}

// TestConveyorGradeNearTail 职责：验证已占用的半层尾链可按真实转向从侧面提前汇入。
// 使用：核对实际锚点、直角带路和容量。边界：满载时和原候选代价已较低时均不覆盖，不得铺设或修改实体。
func TestConveyorGradeNearTail(t *testing.T) {
	for _, swap := range []bool{false, true} {
		point := func(x, y, z float64) vector {
			if swap {
				return vector{y, x, z}
			}
			return vector{x, y, z}
		}
		source := conveyorTestBelt(point(1.8, 2.6, .5))
		source.input = conveyorTestBelt(point(.8, 2.6, .5))
		first, anchor, end := conveyorTestBelt(point(3, 3.4, .5)), conveyorTestBelt(point(3, 2, .5)), conveyorTestBelt(point(4, 2, 0))
		first.output, anchor.output = anchor, end
		index := &denseRoutePortIndex{planned: true}
		index.crossings = &conveyorOccupancy{geometry: index}
		index.crossings.add(first)
		index.crossings.add(anchor)
		env := transportEnvironment{maximum: vector{6, 5, 3}, densePorts: index, disableVerticalBelts: true}
		route := &transportRoute{start: source, end: end, from: &transportRow{}, to: &transportRow{}}
		tail := []*placed{first, anchor, end}
		incoming := map[*placed]int{anchor: 1}
		solve := func(limit float64) ([]vector, int) {
			return env.joinGradeAisle(route, tail, incoming, point(1, 0, 0), 2, limit)
		}
		path, i := solve(100)
		if i != 1 || len(path) < 3 || path[0] != source.a || path[len(path)-1] != anchor.a || index.crossings.cost(path) >= conveyorCrossCost || !env.densePathClear(path, source, anchor) {
			t.Fatal("应合法接入既有半层锚点", path, i)
		}
		if _, i := solve(0); i >= 0 {
			t.Fatal("不应替换低成本方案")
		}
		incoming[anchor] = 3
		if _, i := solve(100); i >= 0 || source.output != nil || anchor.output != end {
			t.Fatal("尾段身份或接入数量被破坏")
		}
	}
}
