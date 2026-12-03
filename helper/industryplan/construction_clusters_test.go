package industryplan

import (
	"context"
	"reflect"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestFactoryClustersKeepStrongLinks 在一个工区装不下全部工序时，保留高流量边及末端孤立设备。
func TestFactoryClustersKeepStrongLinks(t *testing.T) {
	plan := quant.Result{FlowGraph: &quant.FlowGraph{}}
	for i, key := range []string{"a", "b", "c", "d", "e", "f"} {
		plan.Productions = append(plan.Productions, quant.Production{MachineCount: 32})
		plan.FlowGraph.Nodes = append(plan.FlowGraph.Nodes, quant.FlowNode{ID: key, Kind: "production", ProductionIndex: i})
	}
	graph := plan.FlowGraph
	graph.Edges = []quant.FlowEdge{
		{SourceNodeID: "d", TargetNodeID: "e", RatePerMinute: 2, FlowKind: "internal"},
		{SourceNodeID: "a", TargetNodeID: "b", RatePerMinute: 30, FlowKind: "internal"},
		{SourceNodeID: "b", TargetNodeID: "c", RatePerMinute: 20, FlowKind: "internal"},
		{SourceNodeID: "c", TargetNodeID: "d", RatePerMinute: 10, FlowKind: "internal"},
		{SourceNodeID: "e", TargetNodeID: "f", RatePerMinute: 100, FlowKind: "external-input"},
	}
	want := [][]int{{0, 1, 2, 3}, {4}, {5}}
	if got := factoryClusters(plan); !reflect.DeepEqual(got, want) || graph.Edges[0].RatePerMinute != 2 {
		t.Fatalf("内部边分组或原图被改动：%v", got)
	}
}

// TestConstructionClustersUseKnownExistingSites 验证重工区先分担、原分工不变、每个真实工序恰获一个承接点。
func TestConstructionClustersUseKnownExistingSites(t *testing.T) {
	plan := quant.Result{Dataset: "Vanilla", MachineCount: 2048, FlowGraph: &quant.FlowGraph{}}
	for range 64 {
		plan.Productions = append(plan.Productions, quant.Production{RecipeID: 1, MachineID: 2302, MachineCount: 32})
	}
	seed := evaluated{policy: assignment{center: 1}, result: Result{Plan: plan, CenterPlanetID: 1,
		Planets: []PlanetPlan{{PlanetID: 1, Plan: plan}, {PlanetID: 2}, {PlanetID: 3}}}}
	planets := map[int64]Planet{1: {ID: 1, Buildable: true}, 2: {ID: 2, Buildable: true, DrySurface: true},
		3: {ID: 3, Buildable: true}, 4: {ID: 4, Buildable: true, DrySurface: true}}
	world := World{FactoryLandShare: func(_ context.Context, id int64) (float64, bool) { return .5, id == 1 }}
	req := Request{Preference: "construction", ConstructionBeltLevel: 1, ConstructionInserterLevel: 1}
	result, ok := clusteredConstructionSeed(t.Context(), seed, planets, world, req)
	counts := map[int64]int{}
	for _, id := range result.moves {
		counts[id]++
	}
	if !ok || len(result.moves) != 64 || len(counts) != 2 || counts[1] == 0 || counts[2] <= counts[1] || len(seed.policy.moves) != 0 {
		t.Fatalf("工区分担、已知陆面或原方案不符：%v，%v", ok, counts)
	}
}
