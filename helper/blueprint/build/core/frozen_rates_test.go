package build

// 文件职责：用冻结图、序列化报告与真实分流选择器验证份额隔离。使用：并发候选与协议证明回归。边界：几何实体身份按实际编号检验。
import (
	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
	"encoding/json"
	"math/big"
	"testing"
)

// TestFrozenRateIsolation 职责：在派生目标、能力、统计、报告上修改分子。使用：快照复制验收。边界：修改副本不得影响源图。
func TestFrozenRateIsolation(t *testing.T) {
	_, plan, lines := solveLines(t, quant.Request{Targets: []quant.Target{{ItemID: 1101, RateExact: "59"}}})
	plan.DerivedTargetItemIDs = []int{1101}
	plan.DerivedTargets = []quant.DerivedTarget{{ItemID: 1101, RatePerMinute: 59, Exact: quant.ToExactNumber(exact.Int(59))}}
	original, _ := json.Marshal(plan)
	req := newFinalizationCloner().buildRequest(Request{Plan: plan, productions: lines})
	req.Plan.Productions[0].Inputs[0].Exact.Numerator = "11"
	req.Plan.Productions[0].RoundingMarginExact.Numerator = "11"
	req.Plan.FlowGraph.Edges[0].Exact.Numerator = "11"
	req.Plan.FlowGraph.Balances[0].SupplyExact.Numerator = "11"
	req.Plan.Statistics.Power.ConfiguredWorkMWExact.Numerator = "11"
	req.Plan.Statistics.Lines[0].Power.ExpectedMWExact.Numerator = "11"
	req.Plan.DerivedTargetItemIDs[0] = 42
	req.Plan.DerivedTargets[0].Exact.Numerator = "11"
	req.productions[0].facts.ConfiguredGrossOutputs[1101].SetInt64(11)
	after, _ := json.Marshal(plan)
	if string(after) != string(original) {
		t.Fatal("克隆共享精确字段")
	}
	requireFraction(t, lines[0].facts.ConfiguredGrossOutputs[1101], "60")
	summary := newLogisticsSummary(*plan.FlowGraph, Setting{BeltLv: 3})
	summary.PacketBelts = []PacketBeltLoad{{BuildingIndex: 1, ItemID: 1121, itemsRate: exact.Int(7200), packetRate: exact.Int(1800), ItemsPerPacket: 4}}
	if err := transferLogistics(summary, false); err != nil {
		t.Fatal(err)
	}
	clone := newFinalizationCloner().buildLogisticsSummary(*summary)
	clone.PacketBelts[0].ItemsPerMinuteExact.Numerator = "42"
	clone.PacketBelts[0].itemsRate.SetInt64(42)
	if summary.PacketBelts[0].ItemsPerMinuteExact.Numerator != "7200" {
		t.Fatal("逐带证据共享指针")
	}
	requireFraction(t, summary.PacketBelts[0].itemsRate, "7200")
	var restored LogisticsSummary
	raw, _ := json.Marshal(summary)
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	restored.PacketBelts[0].PacketsPerMinuteExact = restored.PacketBelts[0].ItemsPerMinuteExact
	restored.PacketBelts[0].PacketsPerMinute = 7200
	if err := transferLogistics(&restored, true); err == nil {
		t.Fatal("将件数当作货包数仍通过校验")
	}
}

// TestTerminalShareTemplate 职责：验证原生共享末端的三条规范份额。使用：模板准入和缓存。边界：同浮点投影的不同分数也须区分。
func TestTerminalShareTemplate(t *testing.T) {
	g := quant.FlowGraph{}
	for i, id := range []string{"s", "a", "b", "c"} {
		g.Nodes = append(g.Nodes, quant.FlowNode{ID: id, Kind: "production", ProductionIndex: i})
	}
	edge := func(from, to, kind string, item int, n, d int64) quant.FlowEdge {
		r := big.NewRat(n, d)
		return quant.FlowEdge{ID: from + to, SourceNodeID: from, TargetNodeID: to, FlowKind: kind, ItemID: item, Exact: quant.ToExactNumber(r), RatePerMinute: exact.Float64(r)}
	}
	g.Edges = []quant.FlowEdge{edge("s", "a", "internal", 1, 3, 14), edge("s", "b", "internal", 1, 5, 14), edge("s", "c", "internal", 1, 6, 14), edge("a", "b", "internal", 2, 1, 2), edge("b", "out", "target-output", 3, 1, 2), edge("c", "out", "target-output", 4, 1, 2)}
	key := coproductPort{0, 1}
	if got := terminalShareConsumers(&g)[key]; got != [3]int{1, 2, 3} {
		t.Fatalf("3/14、5/14、6/14 模板未识别 %v", got)
	}
	x := edgeAmount(g.Edges[0])
	delta := exact.Add(x, big.NewRat(1, 1000000000000000000))
	g.Edges[0].Exact = quant.ToExactNumber(delta)
	g.Edges[0].RatePerMinute = exact.Float64(delta)
	if _, ok := terminalShareConsumers(&g)[key]; ok {
		t.Fatal("接近 3/14 的份额错误取得等分证明")
	}
	if string(appendRateKey(nil, x)) == string(appendRateKey(nil, delta)) || terminalEqualRate(x, delta) {
		t.Fatal("精确缓存或末端判等错误")
	}
	base := big.NewRat(1, 3)
	cloned := new(big.Rat).Set(base)
	parts, left := matchWholeTransportRows(nil, 0, []rowFlow{{remaining: base}, {remaining: base}}, []rowFlow{{remaining: cloned}, {remaining: cloned}}, big.NewRat(2, 3), exact.One())
	if len(parts) != 2 || left.Sign() != 0 {
		t.Fatal("整行配对按指针或浮点匹配")
	}
}

// TestSplitterStackIdentity 职责：区分堆叠槽与地面物流端口。使用：配送模式五。边界：仅已连接、同轴、指定高度、唯一箱体属于同一装配。
func TestSplitterStackIdentity(t *testing.T) {
	gate := blueprint.Building{Index: 0, ItemID: 2020, ModelIndex: 39}
	box := blueprint.Building{Index: 1, ItemID: 2101, ModelIndex: 51, InputObjIdx: 0, InputFromSlot: 15, InputToSlot: 14, LocalOffset: blueprint.Point{Z: 2}}
	if !isSplitterStorageStack(box, gate) {
		t.Fatal("合法顶槽未识别")
	}
	for _, mutate := range []func(*blueprint.Building){func(b *blueprint.Building) { b.LocalOffset.X = 1 }, func(b *blueprint.Building) { b.LocalOffset.Z = 1 }, func(b *blueprint.Building) { b.InputFromSlot = 0 }, func(b *blueprint.Building) { b.InputObjIdx = -1 }} {
		bad := box
		mutate(&bad)
		if isSplitterStorageStack(bad, gate) {
			t.Fatal("放行了无关箱体")
		}
	}
	other := box
	other.Index = 2
	if _, err := splitterStackOwners([]blueprint.Building{gate, box, other}, map[int32]int{0: 0, 1: 1, 2: 2}); err == nil {
		t.Fatal("顶槽被重复占用")
	}
}
