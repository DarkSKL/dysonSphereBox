package build

// 文件职责：核对真实端口、半格备用和可见走廊的连接策略。
// 使用：单测直接调用布线入口并检查原始逐点路径。边界：不修改端头身份，不把预估路径替代最终实体。
import (
	"context"
	"slices"
	"testing"
)

// TestConveyorAxisPortals 职责：确保出口第一步和最后一步均沿网格轴。使用：包含分数端点、微偏的模组内侧带和带方向的备用接驳。
// 边界：不约束沿同一轴的升降，也不假设所有出口均可用。
func TestConveyorAxisPortals(t *testing.T) {
	first, last := conveyorTestBelt(vector{1.5, 2.5, 0}), conveyorTestBelt(vector{7.75, 6.5, 0})
	first.input = conveyorTestBelt(vector{.5, 2.25, 0})
	last.output = conveyorTestBelt(vector{8.75, 7, 0})
	index := &denseRoutePortIndex{}
	e := transportEnvironment{maximum: vector{10, 10, 5}, densePorts: index, blocked: map[vector]bool{}}
	for _, source := range []bool{true, false} {
		p := first
		if !source {
			p = last
		}
		preferred := vector{1, 1, 0}
		check := func(list []denseRoutePortal) {
			t.Helper()
			if len(list) == 0 {
				t.Fatal("出口全部消失")
			}
			for _, q := range list {
				if q.points[0] != p.a || !denseIntegerNode(q.points[len(q.points)-1]) {
					t.Fatalf("没有接到真实端口和整数网格 %v", q)
				}
				for i := 1; i < len(q.points); i++ {
					a, b := q.points[i-1], q.points[i]
					if a.x != b.x && a.y != b.y {
						t.Fatalf("出口产生斜接 %v", q.points)
					}
				}
			}
		}
		check(e.densePortals(p, first, last, preferred, source, false))
		check(e.denseSidePortals(p, first, last, preferred, source, false))
		list, _ := e.denseLocalPortals(t.Context(), p, first, last, preferred, source, false)
		check(list)
	}
	if conveyorTangent(0, 0) != (vector{}) || conveyorTangent(-1, .25) != (vector{x: -1}) || conveyorTangent(-.5, -.5) != (vector{y: -1}) {
		t.Fatal("零长度或等距切线不稳定")
	}
}

// TestConveyorVisibleBound 职责：已验通路可以约束主路，但不能压过明显更便宜的出口。使用：给同一对端头提供不同上界。
// 边界：成功搜索不写回节点，取消不返回部分解或已有上界。
func TestConveyorVisibleBound(t *testing.T) {
	ctx := context.WithValue(t.Context(), productionPackingKey{}, conveyorLayout(conveyorByLink))
	first, last := conveyorTestBelt(vector{1, 2, 0}), conveyorTestBelt(vector{6, 2, 0})
	first.input = conveyorTestBelt(vector{0, 2, 0})
	last.output = conveyorTestBelt(vector{7, 2, 0})
	e := transportEnvironment{maximum: vector{8, 5, 0}, densePorts: &denseRoutePortIndex{planned: true}, blocked: map[vector]bool{}}
	r := &transportRoute{start: first, end: last, from: &transportRow{}, to: &transportRow{}}
	wide := []vector{{2, 2, 0}, {2, 3, 0}, {3, 3, 0}, {4, 3, 0}, {5, 3, 0}, {5, 2, 0}, last.a}
	short := []vector{{2, 2, 0}, {3, 2, 0}, {4, 2, 0}, {5, 2, 0}, last.a}
	for _, v := range [][]vector{short, wide} {
		before := slices.Clone(v)
		ps, at, _, _, _ := e.findDenseTransportPath(ctx, r, nil, nil, vector{x: 1}, v)
		if at != -1 || !slices.Equal(before, v) || !slices.Equal(ps, short) || first.output != nil || last.input != nil {
			t.Fatalf("上界路径比较或实体提交异常 %v", ps)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if ps, at, _, _, _ := e.findDenseTransportPath(canceled, r, nil, nil, vector{x: 1}, short); len(ps) > 0 || at != -1 {
		t.Fatal("取消后提交了已有路线")
	}
}
