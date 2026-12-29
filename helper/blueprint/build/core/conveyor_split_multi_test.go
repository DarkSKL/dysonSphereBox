package build

// 文件职责：复核多下游联产只有在跨带余料与完整内需同时成立时才具备重排资格。
// 使用：构造含分数行流量的规范边，逐项改变一个前提。边界：不替代成图后的容量与取放校验。

import (
	"testing"

	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// TestConveyorMultiDemandRows 职责：核验跨带余料、最大内需和实际单带能力的精确比较。
// 使用：八台设备、四组双机，余料 65 件，两个内部需求为 25 和 10 件。边界：容量恰好覆盖余料时保留原布局。
func TestConveyorMultiDemandRows(t *testing.T) {
	edge := func(kind string, rate int64) quant.FlowEdge {
		return quant.FlowEdge{SourceNodeID: "producer", ItemID: 1, FlowKind: kind, RatePerMinute: float64(rate), Exact: quant.ToExactNumber(exact.Int(rate))}
	}
	before, after := []int{1, 1, 1, 1, 1, 1, 1, 1}, []int{2, 2, 2, 2}
	p := productionLine{Production: quant.Production{MachineCount: 8}, netOutputs: map[int]materialRate{1: exact.Int(100)}}
	fixture := func() *builder {
		return &builder{
			policy:    &assemblyPolicy{mode: 1, density: densityDense},
			logistics: &LogisticsSummary{beltCapacity: exact.Int(60)},
			flowGraph: &quant.FlowGraph{Edges: []quant.FlowEdge{edge("leftover", 65), edge("internal", 25), edge("internal", 10)}},
		}
	}
	check := func(name string, b *builder, old, next []int, want bool) {
		t.Helper()
		got, err := b.matchesLargeCoProductBranch("producer", 1, p, old, next)
		if err != nil || got != want {
			t.Fatalf("%s 的重排资格为 %v，应为 %v，错误 %v", name, got, want, err)
		}
	}
	b := fixture()
	check("等量整行", b, before, after, true)
	check("原行已能承载", b, after, after, false)
	check("备选行不等长", b, before, []int{2, 1, 2, 3}, false)
	check("新行与内需不匹配", b, before, []int{4, 4}, false)
	b.logistics.beltCapacity = exact.Int(65)
	check("刚好一带", b, before, after, false)
	b.logistics.beltCapacity = exact.Sub(exact.Int(65), exact.Frac(1, 1_000_000_000))
	check("余料略超一带", b, before, after, true)
	for name, change := range map[string]func(*builder){
		"普通布局": func(b *builder) { b.policy.density = densityStandard },
		"固定设施": func(b *builder) { b.policy.mode = 3 },
		"混带":   func(b *builder) { b.setting.UseMixed = true },
		"集装":   func(b *builder) { b.setting.StationInputPilerLevel = 2 },
		"缓存":   func(b *builder) { b.setting.EnableIntermediateBuffer = true },
		"多个余料物品": func(b *builder) {
			v := edge("leftover", 5)
			v.ItemID = 2
			b.flowGraph.Edges = append(b.flowGraph.Edges, v)
		},
		"成品出口":  func(b *builder) { b.flowGraph.Edges[2].FlowKind = "target-output" },
		"物料不守恒": func(b *builder) { b.flowGraph.Edges[1] = edge("internal", 24) },
		"剩余需求超过另一行": func(b *builder) {
			b.logistics.beltCapacity = exact.Int(40)
			b.flowGraph.Edges = []quant.FlowEdge{edge("leftover", 45), edge("internal", 25), edge("internal", 15), edge("internal", 15)}
		},
	} {
		b := fixture()
		change(b)
		check(name, b, before, after, false)
	}
}
