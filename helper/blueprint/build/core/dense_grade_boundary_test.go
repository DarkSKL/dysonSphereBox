package build

// 文件职责：验证限坡单线的额外高度比较门槛。
// 使用：覆盖真实入口类型、有效数量和装备开关。边界：多工序、未限坡与常规规模沿用原有搜索。

import (
	"context"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestDirectCapacityGradeBoundary 职责：限制冲突重试范围。使用：按门槛上下取值。边界：未勾选科技限制或多工序不得触发。
func TestDirectCapacityGradeBoundary(t *testing.T) {
	input := directCapacityInput(512)
	input.request.Setting.DisableVerticalBelts = true
	b := &builder{setting: input.request.Setting, policy: input.policy, flowGraph: input.graph}
	b.policy.search = input.request.search
	b.flowGraph.ProductionOrder = []int{0}
	eligible := func(n int) bool {
		grade, ramp := b.directBoundaryChecks(context.WithValue(context.Background(), generationWorkloadKey{}, n))
		if grade && ramp || ramp && b.setting.DisableVerticalBelts {
			t.Fatal("直连复查策略发生重叠")
		}
		return grade
	}
	if eligible(255) || !eligible(256) || !eligible(512) || !eligible(1023) || eligible(1024) {
		t.Fatal("规模越界")
	}
	b.policy.search.LargeLayoutThreshold = 377
	if eligible(376) || !eligible(377) {
		t.Fatal("直连重试未跟随大厂门槛")
	}
	b.setting.DisableVerticalBelts = false
	if grade, ramp := b.directBoundaryChecks(context.WithValue(context.Background(), generationWorkloadKey{}, 377)); grade || !ramp {
		t.Fatal("陡坡应按独立接头复查")
	}
	if eligible(512) {
		t.Fatal("未勾选时不应改变其他档位")
	}
	b.setting.DisableVerticalBelts = true
	b.flowGraph.Edges[0], b.flowGraph.Edges[1] = b.flowGraph.Edges[1], b.flowGraph.Edges[0]
	if !eligible(512) {
		t.Fatal("不应依赖流边顺序")
	}
	b.flowGraph.Edges = append(b.flowGraph.Edges, quant.FlowEdge{FlowKind: "leftover"})
	if eligible(512) {
		t.Fatal("副产物不适用")
	}
	b.flowGraph.Edges = b.flowGraph.Edges[:2]
	b.flowGraph.ProductionOrder = append(b.flowGraph.ProductionOrder, 1)
	if eligible(512) {
		t.Fatal("多工序不适用")
	}
}

// TestDirectCapacityGradeCrossing 职责：验证反向升坡也算物理交叉。使用：同一格的两个相反高度变化。
// 边界：只对已登记的独立带路复核，真正错层不触发。
func TestDirectCapacityGradeCrossing(t *testing.T) {
	c := &conveyorOccupancy{bins: make(map[[3]int]*conveyorJunction)}
	c.register(conveyorLine(vector{}, vector{x: 1, z: .5}))
	e := &transportEnvironment{disableVerticalBelts: true, densePorts: &denseRoutePortIndex{boundary: &denseBoundaryLayout{gradeCrossing: true}, crossings: c}}
	if !e.gradeBoundaryRetry() || !e.directCapacityCrossed(vector{x: 1}, []vector{{z: .5}}) {
		t.Fatal("相向升坡中点相遇未识别")
	}
	if e.directCapacityCrossed(vector{x: 1, z: 1}, []vector{{z: 1.5}}) {
		t.Fatal("不同层的独立坡道误识别")
	}
	e.disableVerticalBelts = false
	if e.gradeBoundaryRetry() {
		t.Fatal("非限坡方案误用额外重试")
	}
}
