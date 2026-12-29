package build

// 文件职责：验证塔直递模板的选取与普通候选的分工。
// 使用：按配置毛量和规范图构造只有一条内供链的生产请求。边界：这里不代替实物端口验收。
import (
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
	"testing"
)

// TestMatchedStationChainFlows 职责：覆盖等机数、超小毛量差异、反序列举与无效拓扑。
// 使用：派发时就跳过不可能达成逐列匹配的模板。边界：不影响按实际需求取料的其它塔布局。
func TestMatchedStationChainFlows(t *testing.T) {
	var rows []productionLine
	graph := &quant.FlowGraph{}
	for i, name := range []string{"a", "b", "c"} {
		graph.Nodes = append(graph.Nodes, quant.FlowNode{ID: name, Kind: "production", ProductionIndex: i})
		rows = append(rows, productionLine{facts: &quant.ProductionFacts{ConfiguredGrossInputs: map[int]materialRate{10 + i: exact.Int(60)}, ConfiguredGrossOutputs: map[int]materialRate{11 + i: exact.Int(60)}}})
	}
	a := quant.FlowEdge{SourceNodeID: "a", TargetNodeID: "b", FlowKind: "internal", ItemID: 11, RatePerMinute: 30}
	b := quant.FlowEdge{SourceNodeID: "b", TargetNodeID: "c", FlowKind: "internal", ItemID: 12, RatePerMinute: 30}
	graph.Edges = []quant.FlowEdge{{FlowKind: "external-input"}, a, b, {FlowKind: "target-output"}}
	if !matchedStationChainFlows(graph, rows) {
		t.Fatal("完整链应可继续试装")
	}
	graph.Edges = []quant.FlowEdge{b, a}
	if !matchedStationChainFlows(graph, rows) {
		t.Fatal("先看下游不能改变结果")
	}
	rows[1].facts.ConfiguredGrossInputs[11] = exact.Sub(exact.Int(60), exact.Frac(1, 1000000000))
	if matchedStationChainFlows(graph, rows) {
		t.Fatal("实际需求相同但毛量不等")
	}
	rows[1].facts.ConfiguredGrossInputs[11] = exact.Int(60)
	rows[0].facts.ConfiguredGrossInputs = map[int]materialRate{12: exact.Int(60)}
	b.TargetNodeID = "a"
	graph.Edges = []quant.FlowEdge{a, b}
	if matchedStationChainFlows(graph, rows) {
		t.Fatal("两行回流不是三行直递")
	}
	graph.Edges = []quant.FlowEdge{a, a}
	if matchedStationChainFlows(graph, rows) || matchedStationChainFlows(nil, rows) {
		t.Fatal("重复内供或缺图")
	}
}
