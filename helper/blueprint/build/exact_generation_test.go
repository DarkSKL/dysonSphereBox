package build_test

// 文件职责：从公开生成入口独立回放量化、序列化、候选审批与最终编码。
// 使用：四种公开物流模式与内核配送、总线回归。边界：仅核对离线证明和实际编码实体。
import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/quant"
)

// TestExactGenerationModes 职责：用同一受信计划检验跨模式摘要及实体路线。使用：蓝图端到端签核。边界：每组都执行真实工作流。
func TestExactGenerationModes(t *testing.T) {
	plan, err := quant.Solve(context.Background(), quant.Request{Dataset: "Vanilla", Targets: []quant.Target{{ItemID: 1101, RateExact: "59"}}})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []int{1, 2, 3, 4, 5, 6} {
		for _, density := range []string{"standard", "dense"} {
			t.Run(fmt.Sprintf("mode%d/%s", mode, density), func(t *testing.T) {
				var snapshot quant.Result
				if err := json.Unmarshal(raw, &snapshot); err != nil {
					t.Fatal(err)
				}
				concurrency := 1
				if density == "dense" {
					concurrency = 2
				}
				result, err := build.Generate(context.Background(), build.Request{Plan: snapshot, Mode: mode, Density: density, CandidateConcurrency: concurrency})
				if err != nil {
					t.Fatal(err)
				}
				if result.LogisticsSummary == nil || result.LogisticsSummary.FlowGraphDigest != plan.FlowGraph.Digest {
					t.Fatal("生成摘要与量化不同")
				}
				after, err := json.Marshal(snapshot)
				if err != nil || string(after) != string(raw) {
					t.Fatal("生成改写了原始快照")
				}
				document, err := blueprint.Decode(result.Blueprint, true)
				if err != nil || !document.ChecksumValid {
					t.Fatalf("编码回读 %v", err)
				}
				totals := map[string]*big.Rat{}
				for _, lane := range result.LogisticsSummary.Lanes {
					amount, err := quant.ParseExactNumberWithFloat(lane.RatePerMinuteExact, lane.RatePerMinute)
					if err != nil || amount.Sign() <= 0 || len(lane.BuildingIndices) == 0 {
						t.Fatalf("缺少实体或精确份额 %+v", lane)
					}
					for _, i := range lane.BuildingIndices {
						if i < 0 || i >= len(document.Buildings) {
							t.Fatal("lane 引用蓝图外实体")
						}
					}
					if totals[lane.EdgeID] == nil {
						totals[lane.EdgeID] = new(big.Rat)
					}
					totals[lane.EdgeID].Add(totals[lane.EdgeID], amount)
				}
				for _, edge := range plan.FlowGraph.Edges {
					if got := totals[edge.ID]; got == nil || got.Cmp(big.NewRat(59, 1)) != 0 {
						t.Fatalf("边 %s 实际流量 %v", edge.ID, got)
					}
				}
			})
		}
	}
}

// TestMicroscopicFlowReachesEntity 职责：验证极小正流真正生成建筑路径。使用：含直连、配送、塔与总线的正常入口。边界：图标取整不允许反向覆盖业务份额。
func TestMicroscopicFlowReachesEntity(t *testing.T) {
	ctx := context.Background()
	plan, err := quant.Solve(ctx, quant.Request{Dataset: "Vanilla", Targets: []quant.Target{{ItemID: 1101, RateExact: "1/1000000000000"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []int{1, 2, 3, 4, 5, 6} {
		t.Run(fmt.Sprint(mode), func(t *testing.T) {
			result, err := build.Generate(ctx, build.Request{Plan: plan, Mode: mode, Density: "standard", CandidateConcurrency: 1})
			if err != nil {
				t.Fatal(err)
			}
			counts := map[string]int{}
			for _, lane := range result.LogisticsSummary.Lanes {
				v, err := quant.ParseExactNumberWithFloat(lane.RatePerMinuteExact, lane.RatePerMinute)
				if err != nil || v.Cmp(big.NewRat(1, 1000000000000)) != 0 || len(lane.BuildingIndices) == 0 {
					t.Fatalf("缺少微量实体路径 %v %v", v, err)
				}
				counts[lane.EdgeID]++
			}
			for _, e := range plan.FlowGraph.Edges {
				if counts[e.ID] != 1 {
					t.Fatalf("规范边 %s 有 %d 条实体路线", e.ID, counts[e.ID])
				}
			}
		})
	}
}

// TestRefineryAndSprayBlueprints 职责：通过公开入口检验回流、供剂与跨线物料。使用：独立检查真实带注释和净流。边界：读取编码与求解器证明，不把满载当作期望流。
func TestRefineryAndSprayBlueprints(t *testing.T) {
	d, err := quant.LoadDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		mode     int
		id       int
		target   string
		density  string
		rowLimit int
	}{
		{"自产供剂", 1, 106, "25/24", "standard", 0},
		{"双用途供剂", 2, 107, "9/8", "standard", 0},
		{"重整行星塔", 3, 121, "15.0000000000000000001", "standard", 0},
		{"重整独立行", 1, 121, "15.0000000000000000001", "standard", 1},
		{"重整超密度独立行", 1, 121, "15.0000000000000000001", "dense", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scheme := quant.Scheme{SchemeForRecipe: make([]quant.RecipeScheme, len(d.Recipes))}
			req := quant.Request{Dataset: "Vanilla"}
			item := 1114
			if tc.id == 121 {
				req.PinnedRecipes = []quant.PinnedRecipe{{RecipeID: 121, MainItemID: 1114, RateExact: tc.target}}
				req.Settings.MineralizeList = map[string]bool{"氢": true}
			} else {
				scheme.SchemeForRecipe[d.RecipeByID[tc.id]] = quant.RecipeScheme{ProductionMode: 2, IncreasePoints: 1}
				if tc.id == 106 {
					item = 1141
				} else {
					item = 1142
					req.Settings.MineralizeList = map[string]bool{"增产剂 Mk.I": true, "金刚石": true}
				}
			}
			req.Scheme = scheme
			req.Targets = []quant.Target{{ItemID: item, RateExact: tc.target}}
			plan, err := quant.Solve(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			result, err := build.Generate(context.Background(), build.Request{Mode: tc.mode, Density: tc.density, Plan: plan, Setting: build.Setting{BeltLv: 3, InserterLv: 4, MaxMachineInALine: tc.rowLimit}, CandidateConcurrency: 1})
			if err != nil {
				t.Fatal(err)
			}
			summary := result.LogisticsSummary
			if summary.FlowGraphDigest != plan.FlowGraph.Digest {
				t.Fatalf("摘要不匹配")
			}
			totals := map[string]*big.Rat{}
			for _, lane := range summary.Lanes {
				value, err := quant.ParseExactNumberWithFloat(lane.RatePerMinuteExact, lane.RatePerMinute)
				if err != nil || len(lane.BuildingIndices) == 0 {
					t.Fatalf("缺少运输证明 %v", err)
				}
				if totals[lane.EdgeID] == nil {
					totals[lane.EdgeID] = new(big.Rat)
				}
				totals[lane.EdgeID].Add(totals[lane.EdgeID], value)
			}
			for _, edge := range plan.FlowGraph.Edges {
				want, err := quant.FlowEdgeExactRate(edge)
				if err != nil || totals[edge.ID] == nil || totals[edge.ID].Cmp(want) != 0 {
					t.Fatalf("边 %s 不闭合", edge.ID)
				}
			}
		})
	}
}

// TestClosedOilBlueprint 职责：让无外供油氢的两条循环产线进入真实塔口流程。使用：确认同线循环不误作两份外供，喷涂剂按实际运行次数出货。边界：启动库存不写成每分钟输入。
func TestClosedOilBlueprint(t *testing.T) {
	d, err := quant.LoadDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		points, id int
		dose       string
	}{{0, 0, "0"}, {1, 1141, "49/12"}, {2, 1142, "49/24"}, {4, 1143, "49/60"}} {
		t.Run(fmt.Sprint(tc.points), func(t *testing.T) {
			deliver := false
			req := quant.Request{Dataset: "Vanilla", Targets: []quant.Target{{ItemID: 1109, RateExact: "7"}}, FixedSupplies: []quant.FixedSupply{{ItemID: 1006, RateExact: "7", Mode: "exact"}}, PinnedRecipes: []quant.PinnedRecipe{{RecipeID: 121, MainItemID: 1114, RateExact: "7", DeliverProduct: &deliver}, {RecipeID: 58, MainItemID: 1109, RateExact: "7", DeliverProduct: &deliver}}}
			if tc.points > 0 {
				req.Scheme.SchemeForRecipe = make([]quant.RecipeScheme, len(d.Recipes))
				for _, id := range []int{58, 121} {
					req.Scheme.SchemeForRecipe[d.RecipeByID[id]] = quant.RecipeScheme{ProductionMode: 1, IncreasePoints: tc.points}
				}
				req.FixedSupplies = append(req.FixedSupplies, quant.FixedSupply{ItemID: tc.id, Mode: "exact", RateExact: tc.dose})
			}
			plan, err := quant.Solve(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			got, err := build.Generate(context.Background(), build.Request{Plan: plan, Mode: 3, Density: "standard", Setting: build.Setting{NeedCoaterNet: true, BeltLv: 3, InserterLv: 4}, CandidateConcurrency: 1})
			if err != nil {
				t.Fatal(err)
			}
			ports := map[int]*big.Rat{}
			for _, port := range got.LogisticsSummary.ExternalPorts {
				if port.Kind != "external-input" {
					continue
				}
				n, e := quant.ParseExactNumberWithFloat(port.RatePerMinuteExact, port.RatePerMinute)
				if e != nil {
					t.Fatal(e)
				}
				if ports[port.ItemID] == nil {
					ports[port.ItemID] = new(big.Rat)
				}
				ports[port.ItemID].Add(ports[port.ItemID], n)
			}
			if ports[1114] != nil || ports[1120] != nil || ports[1006] == nil || ports[1006].Cmp(big.NewRat(7, 1)) != 0 {
				t.Fatalf("油氢或煤外供不符 %v", ports)
			}
			if tc.points > 0 {
				want, _ := new(big.Rat).SetString(tc.dose)
				if ports[tc.id] == nil || ports[tc.id].Cmp(want) != 0 {
					t.Fatalf("供剂边界 %v，期待 %v", ports[tc.id], want)
				}
			}
		})
	}
}

// TestLegacyFractionalPlanGeneration 职责：核验旧 JSON 中各物料分别经过十进制投影后的分配。使用：一分之三钢材与一件铁块。边界：对重建的旧规范流图执行零差额结算。
func TestLegacyFractionalPlanGeneration(t *testing.T) {
	ctx := context.Background()
	original, err := quant.Solve(ctx, quant.Request{Dataset: "Vanilla", Targets: []quant.Target{{ItemID: 1103, RateExact: "1/3"}}, Settings: quant.Settings{MineralizeList: map[string]bool{"铁块": true}}})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(original)
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatal(err)
	}
	var strip func(any)
	strip = func(v any) {
		switch value := v.(type) {
		case map[string]any:
			for k, x := range value {
				if k == "exact" || strings.HasSuffix(k, "Exact") {
					delete(value, k)
				} else {
					strip(x)
				}
			}
		case []any:
			for _, x := range value {
				strip(x)
			}
		}
	}
	delete(obj, "flowGraph")
	delete(obj, "statistics")
	strip(obj)
	raw, _ = json.Marshal(obj)
	var legacy quant.Result
	if err = json.Unmarshal(raw, &legacy); err != nil {
		t.Fatal(err)
	}
	graph, err := quant.BuildFlowGraph(legacy)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []int{1, 2, 3} {
		t.Run(fmt.Sprint(mode), func(t *testing.T) {
			result, err := build.Generate(ctx, build.Request{Plan: legacy, Mode: mode})
			if err != nil {
				t.Fatal(err)
			}
			if result.LogisticsSummary.FlowGraphDigest != graph.Digest {
				t.Fatal("历史计划重建的摘要不匹配")
			}
		})
	}
}
