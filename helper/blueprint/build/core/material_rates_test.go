package build

// 文件职责：以手算分数复核量化事实、拆行分区、运输份额和最终证据。
// 使用：对抗精度回退、伪造诊断和冻结图指针污染。边界：每个期望值独立写出，不调用被测业务公式生成。
import (
	"context"
	"encoding/json"
	"math/big"
	"strings"
	"testing"

	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// requireFraction 职责：以独立十进制分数核对实际值。使用：所有基准。边界：缺少必需值直接失败。
func requireFraction(t *testing.T, r *big.Rat, want string) {
	t.Helper()
	v, ok := new(big.Rat).SetString(want)
	if !ok || r == nil || r.Cmp(v) != 0 {
		t.Fatalf("得到 %v，要求 %s", r, want)
	}
}

// solveLines 职责：通过生产入口求解并建立蓝图产线视图。使用：交叉校验。边界：测试数据均来自当前 Vanilla。
func solveLines(t *testing.T, req quant.Request) (*quant.Dataset, quant.Result, []productionLine) {
	t.Helper()
	req.Dataset = "Vanilla"
	d, err := quant.LoadDataset(req.Dataset)
	if err != nil {
		t.Fatal(err)
	}
	result, err := quant.Solve(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := validatedLines(context.Background(), result, d)
	if err != nil {
		t.Fatal(err)
	}
	return d, result, lines
}

// TestProductionRateIdentity 职责：从工作流入口复核摘要与取整临界值。使用：二次产能核验。边界：验证前后原始 DTO 均须相同。
func TestProductionRateIdentity(t *testing.T) {
	ctx := context.Background()
	for _, tt := range []struct {
		name             string
		request          quant.Request
		recipe, count    int
		machines, margin string
	}{
		{"iron59", quant.Request{Targets: []quant.Target{{ItemID: 1101, RateExact: "59"}}}, 1, 1, "59/60", "1/60"},
		{"oil15", reformingRequest("15"), 121, 1, "1", "0"},
		{"oil15Plus", reformingRequest("15.0000000000000000001"), 121, 2, "150000000000000000001/150000000000000000000", "149999999999999999999/150000000000000000000"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d, plan, _ := solveLines(t, tt.request)
			req, err := NormalizeInputRequest(ctx, Request{Plan: plan, Mode: 1})
			if err != nil {
				t.Fatal(err)
			}
			ds, err := LoadInputDatasetFacts(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			src, err := ValidateInputPlanSource(ctx, req, ds)
			if err != nil {
				t.Fatal(err)
			}
			proc, err := NormalizeInputProductions(ctx, req, ds, src)
			if err != nil {
				t.Fatal(err)
			}
			flow, err := BuildInputFlowFacts(ctx, proc)
			if err != nil || flow.graph.Digest != plan.FlowGraph.Digest {
				t.Fatalf("摘要复核失败 %v", err)
			}
			left, _ := json.Marshal(plan)
			right, _ := json.Marshal(proc.request.Plan)
			if string(left) != string(right) {
				t.Fatal("输入声明被改写")
			}
			for _, p := range proc.request.productions {
				if p.RecipeID != tt.recipe {
					continue
				}
				if err := quant.VerifyProductionCapacity(d, p.Production); err != nil {
					t.Fatal(err)
				}
				if p.MachineCount != tt.count {
					t.Fatal(p.MachineCount)
				}
				requireFraction(t, p.facts.ExactMachineCount, tt.machines)
				requireFraction(t, p.facts.RoundingMargin, tt.margin)
				if tt.recipe == 1 {
					requireFraction(t, p.facts.PowerMW, "177/500")
					requireFraction(t, p.facts.FullPowerMW, "9/25")
					requireFraction(t, p.facts.ConfiguredGrossOutputs[1101], "60")
				}
				return
			}
			t.Fatal("缺少待核验配方")
		})
	}
}

// reformingRequest 职责：约束重整独立生产。使用：验证净油临界值。边界：外供氢与煤明确区分原型回流。
func reformingRequest(rate string) quant.Request {
	return quant.Request{PinnedRecipes: []quant.PinnedRecipe{{RecipeID: 121, MainItemID: 1114, RateExact: rate}}, Targets: []quant.Target{{ItemID: 1114, RateExact: rate}}, Settings: quant.Settings{MineralizeList: map[string]bool{"氢": true}}}
}

// TestPartitionAndFractionalWorkloads 职责：验证区域边与单机视图有独立精确工况。使用：周期塔、炼油、商城。边界：超出单机能力的份额必须失败。
func TestPartitionAndFractionalWorkloads(t *testing.T) {
	edge := quant.FlowEdge{ID: "one", ItemID: 1101, RatePerMinute: 1, Exact: quant.ToExactNumber(exact.One())}
	sum := new(big.Rat)
	for range 3 {
		part, err := partitionEdge(edge, 3)
		if err != nil {
			t.Fatal(err)
		}
		v, err := quant.FlowEdgeExactRate(part)
		if err != nil {
			t.Fatal(err)
		}
		requireFraction(t, v, "1/3")
		sum.Add(sum, v)
		part.Exact.Numerator = "91"
	}
	requireFraction(t, sum, "1")
	requireFraction(t, edgeAmount(edge), "1")
	d, _, lines := solveLines(t, quant.Request{Targets: []quant.Target{{ItemID: 1101, RateExact: "150"}}})
	p := lines[0]
	for i, share := range []*big.Rat{big.NewRat(2, 5), big.NewRat(3, 10), big.NewRat(3, 10)} {
		machine, err := singleMachineLine(d, p, share)
		if err != nil {
			t.Fatal(err)
		}
		if err := quant.VerifyProductionCapacity(d, machine.Production); err != nil {
			t.Fatal(err)
		}
		requireFraction(t, machine.facts.FullOutputPerMinute, "60")
		want := "45"
		if i == 0 {
			want = "60"
		}
		requireFraction(t, machine.facts.OutputPerMinute, want)
	}
	requireFraction(t, p.facts.OutputPerMinute, "150")
	if _, err := singleMachineLine(d, p, big.NewRat(1, 2)); err == nil {
		t.Fatal("单机过载被接受")
	}
}

// TestRateAllocationBoundaries 职责：验证精确上界与微小尾数。使用：通用输送规划、臂槽和协议取整。边界：只在明确的显示字段执行取整。
func TestRateAllocationBoundaries(t *testing.T) {
	ctx := context.Background()
	for _, tt := range []struct {
		amount string
		parts  int
	}{{"360", 1}, {"360.000000000001", 2}, {"0.000000000001", 1}} {
		v, _ := new(big.Rat).SetString(tt.amount)
		edge := quant.FlowEdge{ID: "in", ItemID: 1001, SourceNodeID: "raw", TargetNodeID: "out", Exact: quant.ToExactNumber(v), RatePerMinute: exact.Float64(v)}
		g := &quant.FlowGraph{Edges: []quant.FlowEdge{edge}}
		allocations, err := planTransportAllocations(ctx, g, nil, exact.Int(360), exact.Int(360), false, false)
		if err != nil || len(allocations) != tt.parts {
			t.Fatalf("%s: %v %v", tt.amount, allocations, err)
		}
		total := new(big.Rat)
		for _, a := range allocations {
			if a.rate.Sign() <= 0 || a.rate.Cmp(big.NewRat(360, 1)) > 0 {
				t.Fatal(a.rate)
			}
			total.Add(total, a.rate)
		}
		requireFraction(t, total, tt.amount)
	}
	requireFraction(t, inserterCapacityPerMinute(4, 2), "3600/7")
	cap := inserterCapacityPerMinute(4, 2)
	for _, test := range []struct {
		rate *big.Rat
		want int
	}{{cap, 1}, {exact.Add(cap, big.NewRat(1, 1000000000000)), 2}} {
		count, err := flyParallelArmCount(test.rate, 4, 2, 3)
		if err != nil || count != test.want {
			t.Fatalf("臂数 %d %v", count, err)
		}
	}
	if beltRateLabel(big.NewRat(225, 1)) != 225 || beltRateLabel(big.NewRat(225000000000001, 1000000000000)) != 226 || monitorRateLabel(big.NewRat(7, 2)) != 4 {
		t.Fatal("显示取整不符合协议")
	}
	if beltRateLabel(big.NewRat(2147483648, 1)) >= 0 || monitorRateLabel(big.NewRat(4294967295, 2)) >= 0 {
		t.Fatal("超出 int32 的速率被接受")
	}
}

// TestProofRejectsMissingOrForgedFlow 职责：分离验证实际路线缺失、同投影篡改和报告 JSON。使用：独立终检。边界：精确金额相差任意正数即失败。
func TestProofRejectsMissingOrForgedFlow(t *testing.T) {
	for _, s := range []string{"1/1000000000000", "1/3"} {
		v, _ := new(big.Rat).SetString(s)
		g := quant.FlowGraph{Digest: "canonical", Edges: []quant.FlowEdge{{ID: "e", SourceNodeID: "source", TargetNodeID: "target", ItemID: 1, FlowKind: "target-output", RatePerMinute: exact.Float64(v), Exact: quant.ToExactNumber(v)}}}
		makeProof := func() *builder {
			b := &builder{flowGraph: &g, logistics: newLogisticsSummary(g, Setting{BeltLv: 1}), all: []*placed{{}}}
			b.logistics.Lanes = []TransportLane{{EdgeID: "e", ItemID: 1, FlowKind: "target-output", SourceNodeID: "source", TargetNodeID: "target", BuildingIndices: []int{0}, rate: exact.Clone(v), capacity: exact.Int(360), utilization: exact.MustQuo(v, exact.Int(360))}}
			b.logistics.ExternalPorts = []BoundaryPort{{EdgeID: "e", ItemID: 1, Kind: "target-output", rate: exact.Clone(v), BuildingIndex: 0}}
			return b
		}
		good := makeProof()
		if err := checkReportedLogisticsConservation(good); err != nil {
			t.Fatal(err)
		}
		if err := transferLogistics(good.logistics, false); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(good.logistics)
		var report LogisticsSummary
		if err := json.Unmarshal(raw, &report); err != nil {
			t.Fatal(err)
		}
		good.logistics = &report
		if err := checkReportedLogisticsConservation(good); err != nil {
			t.Fatal(err)
		}
		for _, mode := range []string{"lost", "under", "over", "missingExact", "corrupt", "digest", "missingPort", "underPort"} {
			b := makeProof()
			lane := &b.logistics.Lanes[0]
			switch mode {
			case "lost":
				b.logistics.Lanes = nil
			case "missingPort":
				b.logistics.ExternalPorts = nil
			case "underPort":
				b.logistics.ExternalPorts[0].rate = exact.Mul(v, exact.Frac(1, 2))
			case "under":
				lane.rate = exact.Mul(v, big.NewRat(999999999999, 1000000000000))
			case "over":
				lane.rate = exact.Mul(v, big.NewRat(1000000000001, 1000000000000))
			case "digest":
				b.logistics.FlowGraphDigest = "else"
			default:
				if err := transferLogistics(b.logistics, false); err != nil {
					t.Fatal(err)
				}
				if mode == "missingExact" {
					lane.RatePerMinuteExact = nil
				} else {
					lane.RatePerMinuteExact.Numerator = "99"
				}
			}
			if err := checkReportedLogisticsConservation(b); err == nil {
				t.Fatalf("%s %s 通过了终检", s, mode)
			}
		}
	}
}

// legacySnapshot 职责：模拟历史 JSON 缺少无损数值的产能快照。使用：验证整份精度身份。边界：不将派生图的 Exact 当作原输入身份。
func legacySnapshot(t *testing.T, p quant.Result) quant.Result {
	t.Helper()
	data, _ := json.Marshal(p)
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	var strip func(any)
	strip = func(v any) {
		switch val := v.(type) {
		case map[string]any:
			for k, x := range val {
				if k == "exact" || strings.HasSuffix(k, "Exact") {
					delete(val, k)
				} else {
					strip(x)
				}
			}
		case []any:
			for _, x := range val {
				strip(x)
			}
		}
	}
	delete(m, "flowGraph")
	delete(m, "statistics")
	strip(m)
	data, _ = json.Marshal(m)
	var restored quant.Result
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	return restored
}

// TestLegacyProductionIdentity 职责：验证纯旧含能力、无能力、部分精确三类快照。使用：超密度工作量与入口。边界：残缺新快照不能降级。
func TestLegacyProductionIdentity(t *testing.T) {
	d, original, _ := solveLines(t, quant.Request{Targets: []quant.Target{{ItemID: 1101, RateExact: "59"}}})
	ctx := context.Background()
	for _, missing := range []bool{false, true} {
		p := legacySnapshot(t, original)
		if missing {
			p.Productions[0].Capacity = nil
		}
		lines, err := validatedLines(ctx, p, d)
		if err != nil || lines[0].facts.StrictExact {
			t.Fatalf("旧快照身份 %v", err)
		}
		set, err := normalizeSetting(Setting{EnableIntermediateBuffer: true})
		if err != nil {
			t.Fatal(err)
		}
		search := DefaultLayoutSearchPolicy()
		if _, err := denseNativeWorkload(ctx, Request{productions: lines, Plan: p, Mode: 1, Density: "dense", Setting: set, search: &search}, d); err != nil {
			t.Fatal(err)
		}
		if (p.Productions[0].Capacity == nil) != missing {
			t.Fatal("历史快照被就地提升")
		}
	}
	original.Productions[0].RoundingMarginExact = nil
	if _, err := validatedLines(ctx, original, d); err == nil {
		t.Fatal("残缺新快照被放行")
	}
}

// TestPhysicalRowShares 职责：在一、二、三台的实体行上分配非终止小数。使用：精确尾数和角色配对。边界：原始流图和台数不能被分区覆盖。
func TestPhysicalRowShares(t *testing.T) {
	d, plan, lines := solveLines(t, quant.Request{Targets: []quant.Target{{ItemID: 1101, RateExact: "1000/3"}}})
	p := lines[0]
	r, err := datasetRecipeForProduction(d, p)
	if err != nil {
		t.Fatal(err)
	}
	rows := []*transportRow{{owner: 0, count: 1, info: p, recipe: r}, {owner: 0, count: 2, info: p, recipe: r}, {owner: 0, count: 3, info: p, recipe: r}}
	parts, err := planTransportAllocations(context.Background(), plan.FlowGraph, rows, exact.Int(360), exact.Int(360), true, true)
	if err != nil {
		t.Fatal(err)
	}
	inputs, outputs := [3]materialRate{}, [3]materialRate{}
	for _, part := range parts {
		if part.from >= 0 {
			outputs[part.from] = exact.Add(outputs[part.from], part.rate)
		}
		if part.to >= 0 {
			inputs[part.to] = exact.Add(inputs[part.to], part.rate)
		}
	}
	for i, want := range []string{"500/9", "1000/9", "500/3"} {
		requireFraction(t, inputs[i], want)
		requireFraction(t, outputs[i], want)
	}
	// 8192 位分母可回放，继续除以 3 使存储分母跨界，必须报错且保留原边。
	denominator := new(big.Int).Lsh(big.NewInt(1), 8191)
	tiny := new(big.Rat).SetFrac(big.NewInt(1), denominator)
	source := quant.FlowEdge{ID: "wide", RatePerMinute: exact.Float64(tiny), Exact: quant.ToExactNumber(tiny)}
	if _, err := partitionEdge(source, 3); err == nil {
		t.Fatal("分区产生超限数值")
	}
	if actual, err := quant.FlowEdgeExactRate(source); err != nil || actual.Cmp(tiny) != 0 {
		t.Fatal("分区失败污染原边", err)
	}
}
