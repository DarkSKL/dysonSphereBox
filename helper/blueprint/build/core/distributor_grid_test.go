package build

// 文件职责：验证大型配送整列首选方案不越权，并保留完整单元手性。
// 使用：覆盖身份、旋转、形态和容量边界。边界：实际碰撞及流量另由完整生成复核。

import (
	"context"
	"testing"
)

// TestDistributorGridEligibility 职责：验证大型配送整列排布的适用范围。
// 使用：检查负载、候选和先后顺序。边界：小厂和已落原料布局不启用。
func TestDistributorGridEligibility(t *testing.T) {
	b := &builder{denseFlyBlackbox: &denseFlyBlackboxState{localSupplyCells: true}}
	for _, tc := range []struct {
		count      int
		group      string
		placed, ok bool
	}{
		{1023, distributorDeliveryGroup, false, false},
		{1024, distributorDeliveryGroup, false, true},
		{2048, distributorSupplyGroup, false, false},
		{2048, distributorDeliveryGroup, true, false},
	} {
		b.denseFlyBlackbox.placedSupplyCells = tc.placed
		ctx := context.WithValue(context.Background(), generationWorkloadKey{}, tc.count)
		ctx = context.WithValue(ctx, largeDistributorFieldKey{}, DistributorCandidateSpec{GroupID: tc.group, Topology: DistributorDenseBlackbox})
		if b.distributorGridEligible(ctx) != tc.ok {
			t.Error(tc)
		}
	}
}

// distributorGridTestCell 职责：构造具有两端引用和货物偏移的单元。
// 使用：为旋转及定位测试指定方向。边界：只用于测试，不是可导出的完整机排。
func distributorGridTestCell(turns int) denseSpatialUnit {
	a, c := &placed{a: vector{2, 1, 0}, b: vector{2, 1, 0}}, &placed{a: vector{20, 9, 0}, b: vector{20, 9, 0}}
	a.record.RecipeID, c.record.RecipeID = 1, 1
	a.output = c
	a.densityCargo.relative = vector{.5, -.5, 1}
	return denseSpatialUnit{entities: []*placed{a, c}, row: &transportRow{quarterTurns: turns}}
}

// TestDistributorGridRotation 职责：验证整组旋转保留引用和货物方向。
// 使用：混入附属单元后再用纯横排重复调用。边界：不得部分旋转或重复改变姿态。
func TestDistributorGridRotation(t *testing.T) {
	b := &builder{}
	units := []denseSpatialUnit{distributorGridTestCell(0), distributorGridTestCell(2), distributorGridTestCell(2)}
	a, c := units[0].entities[0], units[0].entities[1]
	start, end := a.a, c.a
	b.alignDistributorGrid(append(units, denseSpatialUnit{}))
	if a.a != start || units[0].row.quarterTurns != 0 {
		t.Fatal("附属单元不可先转部分设备")
	}
	b.alignDistributorGrid(units)
	if a.a != end || c.a != start || a.output != c || units[0].row.quarterTurns != 2 || a.densityCargo.relative != (vector{-.5, .5, 1}) {
		t.Fatal("整组姿态或货物引用不符")
	}
	b.alignDistributorGrid(units)
	if a.a != end || a.record.Yaw != 180 || a.record.Yaw2 != 180 {
		t.Fatal("重复旋转")
	}
}

// TestDistributorGridOrigins 职责：验证整列种子均分负载且不越界。
// 使用：在给定纬宽内试排七个单元。边界：一列可容纳或朝向混合时沿用原种子。
func TestDistributorGridOrigins(t *testing.T) {
	b := &builder{polarFrame: &densePolarFrame{height: 29, segments: 200, start: -14}}
	var parts []polarUnitOccupancy
	for range 7 {
		parts = append(parts, polarUnitOccupancy{unit: distributorGridTestCell(2), low: vector{}, high: vector{22, 12, 0}})
	}
	guides := b.distributorGridOrigins(parts)
	if len(guides) != len(parts) || guides[2].y <= guides[1].y || guides[3].x <= 0 || guides[6].x <= guides[3].x || guides[3].y != 0 || guides[2].y+12 > 28 {
		t.Fatal("三列负载或边缘越界", guides)
	}
	if b.distributorGridOrigins(parts[:2]) != nil {
		t.Fatal("一列可容纳时应保留原种子")
	}
	parts[1].unit.row.quarterTurns = 0
	if b.distributorGridOrigins(parts) != nil {
		t.Fatal("混向单元不能直接套用整列位置")
	}
}
