package build

// 文件职责：核验同料入口按最终编号聚合及多目标排序的边界。
// 使用：同口多份额、不同料、满载和精确临界值分别覆盖；边界：检查排序信号，不改变硬运力。

import (
	"DysonSphereBox/utils/exact"
	"math/big"
	"testing"
)

// TestDenseInputMarginGroupsPhysicalPorts 职责：分清规范份额与物理端口；使用：比较同料净流的精确分数；边界：不修改原流量，不拿副产物或其它物料抵扣负载。
func TestDenseInputMarginGroupsPhysicalPorts(t *testing.T) {
	supply := func(id, item int, n int64) BoundaryPort {
		return BoundaryPort{BuildingIndex: id, ItemID: item, Kind: "external-input", rate: exact.Int(n)}
	}
	capacity := exact.Int(360)
	a, b, c := supply(0, 1007, 180), supply(0, 1007, 180), supply(9, 1007, 240)
	out := supply(7, 1007, 1)
	out.Kind = "leftover"
	missing := supply(13, 1007, 1)
	missing.rate = nil
	for i, ports := range [][]BoundaryPort{{a, b}, {a, b, supply(9, 1005, 90)}, {a, b, out}, {a, b, supply(8, 1007, 325)}, {a, b, missing}, {supply(0, 1007, 342), c}} {
		if _, _, v := denseInputMargin(ports, capacity); v != 0 {
			t.Fatalf("情形%d出现虚假余量 %g", i, v)
		}
	}
	for i, tt := range []struct {
		rate materialRate
		want float64
	}{{exact.Int(180), 1}, {exact.Frac(342, 2), .5}, {exact.Int(162), 0}, {exact.Frac(649, 4), .25 / 18}} {
		orig := new(big.Rat).Set(tt.rate)
		b.rate = tt.rate
		port, item, v := denseInputMargin([]BoundaryPort{a, b, c, out}, capacity)
		if port != 0 || v != tt.want || v > 0 && item != 1007 {
			t.Fatalf("情形%d发生偏差，入口 %d 物料 %d 得分 %g", i, port, item, v)
		}
		if tt.rate.Cmp(orig) != 0 || a.rate.Cmp(exact.Int(180)) != 0 || capacity.Cmp(exact.Int(360)) != 0 {
			t.Fatal("规范分数被修改")
		}
	}
}

// TestDenseInputMarginRank 职责：多个余量信号独立参与安全下界；使用：核对端口选择、面积和风险互不抵消；边界：同分保留首个入口。
func TestDenseInputMarginRank(t *testing.T) {
	ports := []BoundaryPort{}
	for i, n := range []int64{351, 360, 360, 100} {
		ports = append(ports, BoundaryPort{Kind: "external-input", BuildingIndex: i, ItemID: 17, rate: exact.Int(n)})
	}
	if idx, _, risk := denseInputMargin(ports, exact.Int(360)); idx != 1 || risk != 1 {
		t.Fatal("未选择首个最高负载入口")
	}
	m := LayoutMetrics{acceptedAspect: 2.5, preferredAspect: 1.4, EnvelopeArea: 100, EnvelopeAspectRatio: 1, localBeltRisk: true, inputMarginCost: 1}
	if candidateEnvelopeCost(m) != 144 || denseEnvelopeDominated(144, m) || !denseEnvelopeDominated(145, m) {
		t.Fatal("合并代价和面积下界不一致")
	}
	other := m
	other.localBeltRisk = false
	other.EnvelopeArea = 110
	if !BetterLayoutCandidate(other, 0, m, 0) || BetterLayoutCandidate(other, 1, m, 0) {
		t.Fatal("余量与局部间距相互抵消或越过设施层级")
	}
}
