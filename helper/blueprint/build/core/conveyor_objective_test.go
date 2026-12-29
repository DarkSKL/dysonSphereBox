package build

// 文件职责：验证面向带路的完整成品择优、严格支配和布局候选的作用域。
// 使用：用成本界、比较器和实物上界相互核对。边界：不以设备面积或线长中的任一项替代完整质量判定。

import (
	"context"
	"math"
	"slices"
	"testing"

	"DysonSphereBox/helper/blueprint"
)

// TestConveyorObjectivePriorities 职责：固定形状与设施优先序。使用：比较紧凑多折与稍宽直连的两张成品。边界：不淘汰面积或代价相等的候选。
func TestConveyorObjectivePriorities(t *testing.T) {
	a := LayoutMetrics{EnvelopeArea: 100, EnvelopeAspectRatio: 1.2, acceptedAspect: 2, preferredAspect: 1.4, conveyorEffort: 400}
	b := a
	b.EnvelopeArea, b.conveyorEffort = 120, 50
	if !BetterLayoutCandidate(b, 1, a, 1) || BetterLayoutCandidate(b, 2, a, 1) || BetterLayoutCandidate(a, 1, b, 1) {
		t.Fatal("设施与走线的优先顺序不符")
	}
	b.EnvelopeAspectRatio = 2.5
	if BetterLayoutCandidate(b, 0, a, 1) {
		t.Fatal("未通过形状验收的图因节省设备胜出")
	}
	if !((LayoutCeiling{2, 1, 200}).TighterThan(LayoutCeiling{2, 2, 100})) || (LayoutCeiling{2, 2, 200}).TighterThan(LayoutCeiling{2, 2, 200}) || (LayoutCeiling{2, 1, 20}).TighterThan(LayoutCeiling{3, 2, 200}) {
		t.Fatal("严格支配使用了不同模式或同分")
	}
	records := []blueprint.Building{{ItemID: 2107}, {ItemID: 2103}, {ItemID: 2104}, {ItemID: 2002}}
	for i, want := range []int{0, 1, 2, 2} {
		if got := ceilingFacilities(i+1, records); got != want {
			t.Errorf("模式 %d 设施数 %d", i+1, got)
		}
	}
}

// TestConveyorCostLowerBound 职责：对面积、固定带数、附加接驳、拥堵和入口余量检查成本单调性。使用：覆盖小图和大图。边界：下界仅适用于同一比较档。
func TestConveyorCostLowerBound(t *testing.T) {
	for _, area := range []float64{1, 60, 240, 2000, 90000} {
		for _, n := range []int{0, 6, 200, 5000} {
			a := LayoutMetrics{EnvelopeArea: area, BeltCount: n, conveyorEffort: float64(n) / 2}
			floor := candidateEnvelopeCost(a)
			a.conveyorEffort += 20
			routed := candidateEnvelopeCost(a)
			a.EnvelopeArea++
			a.inputMarginCost, a.localBeltRisk, a.coProductMargin = .5, true, .25
			if floor+1e-6 < area || routed < floor || candidateEnvelopeCost(a) < routed {
				t.Fatal("成本下界高于补全的可行方案")
			}
		}
	}
	for x := .25; x <= 40; x += .25 {
		for y := .25; y <= 20; y += .25 {
			for _, ratio := range []float64{1, .996, .98} {
				// 每侧向中点收缩的上界由包络格宽决定，设备可不对称地落在两侧。
				minSpan := x - (math.Ceil(x)+1)*(1-ratio)
				if floor := orthogonalAreaFloor(x, y, ratio); floor > (math.Ceil(minSpan)+1)*(math.Ceil(y)+1) {
					t.Fatalf("面积下界过高 %g*%g，比例 %g，得到 %g", x, y, ratio, floor)
				}
			}
		}
	}
}

// TestConveyorPlacementOrder 职责：检查固定优先级的工序网次序。使用：并行供料、断开的单元及取消。边界：局部排序不改变输入图与其他候选的策略。
func TestConveyorPlacementOrder(t *testing.T) {
	g := [][]int{{1}, {0, 2, 2}, {1, 1}, nil}
	want := []int{0, 1, 2, 3}
	for range 4 {
		order, err := rankedPlacementOrder(context.Background(), g, []int{5, 0, 0, 1})
		if err != nil || !slices.Equal(order, want) {
			t.Fatalf("工序优先级 %v，%v", order, err)
		}
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if _, err := rankedPlacementOrder(ctx, g, nil); err == nil {
		t.Fatal("取消未传递")
	}
	parent := context.Background()
	if conveyorPlanning(parent) || !conveyorPlanning(conveyorLayout(conveyorByLink).apply(parent)) || conveyorPlanning(parent) {
		t.Fatal("规划开关泄漏")
	}
}
