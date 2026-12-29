package build

// 文件职责：验证额外分排的运力收益与开关范围。
// 使用：构造只有一进一出的精确生产事实；边界：不修改量化台数，不依赖游戏或真实字典。

import (
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
	"slices"
	"testing"
)

// reserveFixture 职责：构造单出口直连测试输入；使用：固定一档带和每分钟六十件原料；边界：额定运力由用例控制。
func reserveFixture(machines int) (*builder, productionLine, quant.Recipe) {
	b := &builder{policy: &assemblyPolicy{mode: 1, density: densityStandard}, logistics: &LogisticsSummary{beltCapacity: exact.Int(360)}, flowGraph: &quant.FlowGraph{Edges: []quant.FlowEdge{{ItemID: 20, TargetNodeID: "t"}}}}
	p := productionLine{Production: quant.Production{MachineCount: machines, MachineType: 2}, facts: &quant.ProductionFacts{ExactMachineCount: exact.Int(int64(machines)), SingleMachineRecipeInputs: map[int]materialRate{10: exact.Int(60)}, SingleMachineGrossOutputs: map[int]materialRate{20: exact.Int(10)}}}
	return b, p, quant.Recipe{Items: []int{10}, Results: []int{20}}
}

// TestDirectBeltGroupsDemandBoundary 职责：交叉核对精确台数、带宽与分排；使用：从整带临界点两侧取值；边界：已有余量、过度拆行和单台无解时保留原样。
func TestDirectBeltGroupsDemandBoundary(t *testing.T) {
	b, p, r := reserveFixture(12)
	in := []int{6, 6}
	if got := b.preferDirectBeltGroups(p, r, in); !slices.Equal(got, []int{4, 4, 4}) || !slices.Equal(in, []int{6, 6}) {
		t.Fatalf("普通分排或输入被改写 %v %v", got, in)
	}
	p.facts.ExactMachineCount = exact.Frac(57, 5)
	if !slices.Equal(b.preferDirectBeltGroups(p, r, in), in) {
		t.Fatal("正好 95% 不应拆行")
	}
	p.facts.ExactMachineCount = exact.Frac(11400000001, 1000000000)
	if got := b.preferDirectBeltGroups(p, r, in); !slices.Equal(got, []int{4, 4, 4}) {
		t.Fatalf("临界上方的精确需求被截断 %v", got)
	}
	p.facts.SingleMachineGrossOutputs[20], p.facts.SingleMachineRecipeInputs[10] = p.facts.SingleMachineRecipeInputs[10], exact.Int(7)
	if got := b.preferDirectBeltGroups(p, r, in); !slices.Equal(got, []int{4, 4, 4}) {
		t.Fatalf("遗漏产物端压力 %v", got)
	}
	b, p, r = reserveFixture(36)
	in = []int{6, 6, 6, 6, 6, 6}
	if got := b.preferDirectBeltGroups(p, r, in); !slices.Equal(got, in) {
		t.Fatalf("不能增加两排 %v", got)
	}
	b, p, r = reserveFixture(2)
	p.facts.SingleMachineRecipeInputs[10] = exact.Int(360)
	if got := b.preferDirectBeltGroups(p, r, []int{1, 1}); !slices.Equal(got, []int{1, 1}) {
		t.Fatalf("单台已满载 %v", got)
	}
}

// TestDirectBeltGroupsScope 职责：隔离分流、配方、模式和特殊物流；使用：单排拆分时比较真实需求方；边界：同一目标多条边只计一个目的。
func TestDirectBeltGroupsScope(t *testing.T) {
	b, p, r := reserveFixture(6)
	in := []int{6}
	if got := b.preferDirectBeltGroups(p, r, in); !slices.Equal(got, []int{3, 3}) {
		t.Fatalf("整带没有分排 %v", got)
	}
	b.flowGraph.Edges = append(b.flowGraph.Edges, quant.FlowEdge{ItemID: 20, TargetNodeID: "t"}, quant.FlowEdge{ItemID: 10, TargetNodeID: "u"}, quant.FlowEdge{FlowKind: "external-input", ItemID: 20, TargetNodeID: "u"})
	if b.dividedDirectOutput(20) {
		t.Fatal("相同目标、外供或其他物料不能误判为多个下游")
	}
	keep := func() {
		t.Helper()
		if got := b.preferDirectBeltGroups(p, r, in); !slices.Equal(got, in) {
			t.Fatalf("应保留原行 %v", got)
		}
	}
	b.flowGraph.Edges = append(b.flowGraph.Edges, quant.FlowEdge{ItemID: 20, TargetNodeID: "u"})
	keep()
	b.flowGraph = nil
	keep()
	b, p, r = reserveFixture(6)
	b.policy.mode = 2
	keep()
	b, p, r = reserveFixture(6)
	b.policy.separateBelts = true
	keep()
	b, p, r = reserveFixture(6)
	p.MachineType = 6
	keep()
	b, p, r = reserveFixture(6)
	p.IncreasePoints = 1
	keep()
	b, p, r = reserveFixture(6)
	r.Items = []int{10, 30}
	keep()
	b, p, r = reserveFixture(6)
	r.Results = []int{20, 30}
	keep()
	b, p, r = reserveFixture(6)
	p.facts.SingleMachineRecipeInputs = nil
	keep()
	b, p, r = reserveFixture(6)
	p.facts.SingleMachineGrossOutputs = nil
	keep()
	b, p, r = reserveFixture(6)
	p.facts = nil
	keep()
	b, p, r = reserveFixture(6)
	b.logistics = nil
	keep()
}

// TestDirectBeltGroupsConservation 职责：穷举额定容量上下的真实分排；使用：对两类几何逐行核算；边界：任何额外排均满足目标余量、设备守恒和原行上限。
func TestDirectBeltGroupsConservation(t *testing.T) {
	for _, density := range []string{densityStandard, densityDense} {
		changed := 0
		for cap := 2; cap <= 25; cap++ {
			for n := 2; n <= 98; n++ {
				b, p, r := reserveFixture(n)
				b.policy.density = density
				b.logistics.beltCapacity = exact.Int(int64(cap * 60))
				groups := (n + cap - 1) / cap
				in := make([]int, groups)
				for j := range in {
					in[j] = min(cap, n-j*cap)
				}
				got := b.preferDirectBeltGroups(p, r, in)
				if slices.Equal(got, in) {
					continue
				}
				changed++
				if len(got) != len(in)+1 {
					t.Fatalf("多拆 %v → %v", in, got)
				}
				sum := 0
				for _, count := range got {
					if count < 1 || count > slices.Max(in) || count*20 > cap*19 {
						t.Fatalf("额定约束失效 %v → %v", in, got)
					}
					sum += count
				}
				if sum != n {
					t.Fatalf("机器不守恒 %v → %v", in, got)
				}
			}
		}
		if changed < 100 {
			t.Fatalf("%s 覆盖不足 %d", density, changed)
		}
	}
}

// TestDenseLocalRiskBound 职责：按画幅限制间距补偿；使用：小、中、大三档；边界：保持真实面积，剪枝与选择的比较口径一致。
func TestDenseLocalRiskBound(t *testing.T) {
	for _, v := range [][2]float64{{100, 121}, {625, 729}, {1600, 1849}, {10000, 10609}} {
		m := LayoutMetrics{acceptedAspect: 2.5, preferredAspect: 1.4, EnvelopeArea: v[0], EnvelopeAspectRatio: 1, localBeltRisk: true}
		if candidateEnvelopeCost(m) != v[1] || m.EnvelopeArea != v[0] || denseEnvelopeDominated(v[1], m) || !denseEnvelopeDominated(v[1]+1, m) {
			t.Fatalf("代价边界 %v", v)
		}
	}
}

// TestDenseBeltGroupFanout 职责：验证密铺续行填充时保留分流平衡；使用：相同总量分别接同一目标和不同目标；边界：缺少流向时不推定可连续供给。
func TestDenseBeltGroupFanout(t *testing.T) {
	b, p, r := reserveFixture(16)
	b.policy.density = densityDense
	groups := []int{6, 6, 4}
	if got := b.preferDirectBeltGroups(p, r, groups); !slices.Equal(got, []int{5, 5, 5, 1}) {
		t.Fatalf("同一目标应在余量范围填充 %v", got)
	}
	for _, target := range []string{"other", ""} {
		b.flowGraph.Edges = []quant.FlowEdge{{ItemID: 20, TargetNodeID: target}, {ItemID: 20, TargetNodeID: "t"}}
		if got := b.preferDirectBeltGroups(p, r, groups); !slices.Equal(got, []int{4, 4, 4, 4}) {
			t.Fatalf("多个下游或流向未知应均衡 %v", got)
		}
	}
}
