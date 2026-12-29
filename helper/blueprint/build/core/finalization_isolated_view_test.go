package build

// 文件职责：复核终检深复制字段、身份和预算计量。
// 使用：从冻结关系恢复多个彼此独立的校验视图。边界：边界类型沿用专属标记，不恢复装配函数。

import (
	"DysonSphereBox/helper/blueprint"
	"testing"
)

// TestFinalizationIsolatedView 职责：校验一次复制保留环、内部别名、边界类型、独立参数和内存计量。
// 使用：比较冻结和恢复的复制字节。边界：任一视图修改都不得改变定稿或另一视图。
func TestFinalizationIsolatedView(t *testing.T) {
	a := &placed{record: blueprint.Building{ItemID: 2001, Parameters: []int32{8, 3}}}
	b := &placed{record: blueprint.Building{ItemID: 2002}, input: a}
	a.output = b
	source := &builder{all: []*placed{a, b}, directBoundaryUnits: finalizationBoundaryMarker, policy: &assemblyPolicy{mode: 2}, busLayerBelts: map[int][]*placed{7: {b}}, machineLines: []*line{{all: []*placed{a, b}}}}
	first, second := newFinalizationCloner(), newFinalizationCloner()
	fixed := captureFinalizationEvidence(source, first)
	view := fixed.validationView(second)
	if first.bytes != second.bytes || view.directBoundaryUnits == nil || view.policy == fixed.policy || view.policy.mode != 2 {
		t.Fatalf("证据字段或预算变化 %d %d", first.bytes, second.bytes)
	}
	if view.all[0].output != view.all[1] || view.all[1].input != view.all[0] || view.busLayerBelts[7][0] != view.all[1] || view.machineLines[0].all[0] != view.all[0] {
		t.Fatal("图内实体身份或环丢失")
	}
	view.all[0].record.Parameters[0] = 42
	view.policy.mode = 1
	view.busLayerBelts[7][0] = nil
	again := fixed.validationView(newFinalizationCloner())
	if again.all[0].record.Parameters[0] != 8 || again.policy.mode != 2 || again.busLayerBelts[7][0] != again.all[1] || again.all[0] == view.all[0] || again.all[0] == fixed.all[0] {
		t.Fatal("视图与冻结记录串写")
	}
}
