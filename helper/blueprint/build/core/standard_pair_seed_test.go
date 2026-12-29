package build

// 文件职责：检验独立双面排能否在搜索初期提前分栏以及落位后是否保持厂界朝向。
// 使用：用手算跨度和真实接头的简化坐标进行验证。边界：不替代原型槽位和完整球面复核。

import (
	"context"
	"testing"
)

// TestStandardPairSeedSpan 职责：核实预判只按双面实物跨度和纬带边界提前派发。
// 使用：临界单列、单侧尾排、越过单区和地面料口不足。边界：不按具体配方及图纸编号划分规模。
func TestStandardPairSeedSpan(t *testing.T) {
	plan := standardCompactPair{machineY: [2]float64{-2, 2}}
	for _, v := range []struct {
		counts   []int
		latitude int
		want     bool
	}{
		{nil, 10, false}, {[]int{4}, 3, false}, {[]int{4, 4}, 8, false}, {[]int{4, 4}, 7, true},
		{[]int{4, 4, 1}, 8, false}, {[]int{4, 4, 2}, 8, true}, {[]int{4, 4, 2}, 2, false},
		{[]int{4, 4, 0}, 7, false}, {[]int{4, 4, 4}, 0, false},
	} {
		if got := plan.needsStandardColumns(v.counts, v.latitude); got != v.want {
			t.Fatalf("分组 %v 纬带 %d 提前派发 %t", v.counts, v.latitude, got)
		}
	}
}

// TestStandardPairSeedBoundary 职责：确认分栏后仍以同一侧的真实供料和出货口接线。
// 使用：故意构造纵向投影更短、会被通用距离规则旋转的端点。边界：未完成分栏的候选必须仍采用通用选向。
func TestStandardPairSeedBoundary(t *testing.T) {
	for _, fixed := range []bool{true, false} {
		inlet := &placed{a: vector{8, 0, 0}}
		outlet := &placed{a: vector{8, 1, 0}}
		row := &transportRow{}
		b := &builder{standardPairColumns: fixed, all: []*placed{{a: vector{0, 0, 0}}, inlet, outlet, {a: vector{26, 2, 0}}}, transportRoutes: []*transportRoute{{to: row, end: inlet}, {from: row, start: outlet}}}
		b.orientProductionInlets(context.Background(), []*transportRow{row}, 40)
		if fixed != (row.quarterTurns == 0) {
			t.Fatalf("分栏=%t 实际旋转=%d", fixed, row.quarterTurns)
		}
	}
}

// TestStandardPairPowerMargin 职责：验证能腾出边界空间时采用较矮分栏，条件不足时仍保留完整合法布局。
// 使用：同一实物行距下比较不同跨度和余排。边界：可建单列、错误高度不可因留白策略被强制切换。
func TestStandardPairPowerMargin(t *testing.T) {
	p := DefaultLayoutShapePolicy()
	p.MaxAspect = 2.5
	p.UniformStripAspect = 8
	strip := standardPairStrip{n: 103, width: 47.25, height: 720.93, step: 7, block: 7, capacity: 161}
	if grid, ok := strip.withPowerMargin(299, &p); !ok || grid.columns != 6 || grid.rows != 18 {
		t.Fatalf("未给高密排留足边界 %v", grid)
	}
	strip.n = 137
	strip.height = 958.93
	strip.capacity = 151
	if grid, ok := strip.withPowerMargin(345, &p); !ok || grid.columns != 7 || grid.rows != 20 {
		t.Fatalf("过窄预判丢失合法布局 %v", grid)
	}
	strip.n = 22
	strip.height = 153.93
	strip.capacity = 161
	if _, ok := strip.withPowerMargin(210, &p); ok {
		t.Fatal("可行连续单列被前置分栏")
	}
	if _, ok := strip.withPowerMargin(0, &p); ok {
		t.Fatal("非法高度被放行")
	}
}
