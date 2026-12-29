package build

// 文件职责：核验密铺局部投影的提示范围和占地比较上限；使用：与原球面合并校验独立回归；边界：局部近邻只参与择优。

import (
	"context"
	"errors"
	"testing"

	"DysonSphereBox/helper/blueprint"
)

// TestLocalBeltProjectionScope 职责：以两条异物料折带验证先平滑后分桶；使用：同区近邻及乱序原编号；边界：不同区域、不同模型、已确认同料不加提示。
func TestLocalBeltProjectionScope(t *testing.T) {
	belt := func(i, next int32, x, y float32) blueprint.Building {
		return blueprint.Building{Index: i, OutputObjIdx: next, InputObjIdx: -1, ItemID: 2001, ModelIndex: 35, LocalOffset: blueprint.Point{X: x, Y: y}}
	}
	r := []blueprint.Building{
		belt(28, 73, 0, 0), belt(73, 15, 1, 0), belt(15, -1, 2, 0),
		belt(17, 56, .3, -1), belt(56, 84, 1.3, 0), belt(84, -1, .3, 1),
	}
	lanes := []TransportLane{{ItemID: 1001, BuildingIndices: []int{0, 1, 2}}, {ItemID: 1002, BuildingIndices: []int{3, 4, 5}}}
	check := func(want bool) {
		t.Helper()
		a, b, risk, err := denseLocalBeltPair(context.Background(), r, lanes)
		if err != nil || want != risk || risk && (a != 73 || b != 56) {
			t.Fatalf("近邻 %d/%d，得到 %v，希望 %v，错误 %v", a, b, risk, want, err)
		}
	}
	check(true)
	lanes[1].ItemID = 1001
	check(false)
	lanes = append(lanes, TransportLane{ItemID: 1005, BuildingIndices: []int{4}})
	check(true)
	lanes = nil
	check(true)
	for i := 3; i < len(r); i++ {
		r[i].AreaIndex = 1
	}
	check(false)
	for i := 3; i < len(r); i++ {
		r[i].AreaIndex = 0
		r[i].ItemID = 2002
		r[i].ModelIndex = 36
	}
	check(false)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, risk, err := denseLocalBeltPair(ctx, r, lanes); !errors.Is(err, context.Canceled) || risk {
		t.Fatalf("取消未正确传播 %v", err)
	}
}

// TestLocalBeltMarginOrdering 职责：检查面积上界与完整排序一致；使用：已验收方案仅允许有限占地交换；边界：不越过形状、设施和硬验收层。
func TestLocalBeltMarginOrdering(t *testing.T) {
	m := LayoutMetrics{acceptedAspect: 2.5, preferredAspect: 1.4, EnvelopeArea: 100, EnvelopeAspectRatio: 1, localBeltRisk: true}
	next := m
	next.localBeltRisk = false
	next.EnvelopeArea = 120
	if !BetterLayoutCandidate(next, 0, m, 0) || BetterLayoutCandidate(m, 0, next, 0) || denseEnvelopeDominated(120, m) {
		t.Fatal("较安全的相近候选被排除")
	}
	if BetterLayoutCandidate(next, 1, m, 0) {
		t.Fatal("越过设施档次")
	}
	next.EnvelopeAspectRatio = 3
	if BetterLayoutCandidate(next, 0, m, 0) {
		t.Fatal("越过形状限制")
	}
	next.EnvelopeAspectRatio = 1
	for _, area := range []float64{121, 122} {
		next.EnvelopeArea = area
		if !BetterLayoutCandidate(m, 0, next, 0) || BetterLayoutCandidate(next, 0, m, 0) {
			t.Fatalf("近邻提示导致过量扩大占地 %g", area)
		}
	}
	if !denseEnvelopeDominated(122, m) || m.EnvelopeArea != 100 || candidateEnvelopeCost(m) != 121 {
		t.Fatal("实际面积被改写或下界过宽")
	}
}
