package build

// 文件职责：覆盖配送极区窗口排序和单带接线前的容量判断。
// 使用：配送布局回归。边界：合格包络只是必要条件，实际路线仍由生成和终检验证。

import (
	"context"
	"errors"
	"slices"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
)

// TestFlyPolarEdgeWindowOrder 职责：核对外缘优先窗由实际边界负担决定；使用：回归非扩带球面枚举。
// 边界：保留完整规格集合和其它候选的相对顺序，南北两端仍采用原始镜像顺序。
func TestFlyPolarEdgeWindowOrder(t *testing.T) {
	search := DefaultLayoutSearchPolicy()
	options := DefaultSurfaceSearchOptions()
	options.PolarWindowRows = []int{24, 40, 32, 48}
	edges := []quant.FlowEdge{
		{ItemID: 1001, FlowKind: "external-input"},
		{ItemID: 1002, FlowKind: "external-input"},
		{ItemID: 1003, FlowKind: "external-input"},
		{ItemID: 1004, FlowKind: "external-input"},
		{ItemID: 1005, FlowKind: "external-input"},
		{ItemID: 1006, FlowKind: "external-input"},
		{ItemID: 1101, FlowKind: "target-output"},
		{ItemID: 1102, FlowKind: "leftover"},
	}
	for _, zone := range []string{"ring5-south-south", "ring5-north-north"} {
		t.Run(zone, func(t *testing.T) {
			layout := &SurfaceLayout{Mode: "explicitTropic", LatitudeZone: zone, GridSegment: 200}
			input := &PreparedInput{request: Request{Mode: 2, Density: densityDense, Plan: quant.Result{MachineCount: 7}, search: &search, SurfaceLayout: layout}}
			original, err := EnumerateSurfaceCandidates(context.Background(), input, options)
			if err != nil {
				t.Fatal(err)
			}
			input.graph = &quant.FlowGraph{Edges: edges}
			prioritized, err := EnumerateSurfaceCandidates(context.Background(), input, options)
			if err != nil {
				t.Fatal(err)
			}
			var lead, remaining []SurfaceCandidateSpec
			for _, spec := range original {
				if spec.Strategy == "native-window" && spec.ExtentRows == 32 {
					lead = append(lead, spec)
				} else {
					remaining = append(remaining, spec)
				}
			}
			want := append(lead, remaining...)
			if len(prioritized) == 0 || prioritized[0].ExtentRows != 32 || !slices.Equal(prioritized, want) {
				t.Fatalf("只应稳定前移32行窗口，得到 %+v", prioritized)
			}
		})
	}
	input := &PreparedInput{
		request: Request{Mode: 2, Density: densityDense, Plan: quant.Result{MachineCount: 1}},
		graph:   &quant.FlowGraph{Edges: edges[:1]},
	}
	selection, _ := densityLatitudeSelectionFor("ring5-south-south")
	extents := slices.Clone(options.PolarWindowRows)
	prioritizeFlyPolarEdgeWindow(input, selection, extents)
	if !slices.Equal(extents, options.PolarWindowRows) {
		t.Fatalf("较小占地应保留24行优先，得到 %v", extents)
	}
}

// TestFlySingleBandPreflight 职责：区分固定设施与可变带尾的占地；使用：回归南极边缘选区的接线前判断。
// 边界：同一组固定设施在原生窗口中交给窗口规则处理，预检过程中不移动实体。
func TestFlySingleBandPreflight(t *testing.T) {
	layout := &SurfaceLayout{Mode: "explicitTropic", GridSegment: 200, LatitudeZone: "ring5-south-south"}
	request := Request{Mode: 2, Density: densityDense, SurfaceLayout: layout}
	box := &placed{record: blueprint.Building{ItemID: 2101}}
	machine := &placed{a: vector{x: 3, y: 2}, record: blueprint.Building{ItemID: 2303, RecipeID: 1}}
	tail := &placed{a: vector{x: 300, y: 100}, record: blueprint.Building{ItemID: 2002}}
	b := &builder{all: []*placed{box, machine, tail}}
	if err := b.preflightFlySingleBand(request); err != nil {
		t.Fatalf("固定设施可容纳，带尾应交给完整核验：%v", err)
	}
	machine.a.x = 35
	err := b.preflightFlySingleBand(request)
	var failure *blueprint.Error
	if !errors.As(err, &failure) || failure.Code != "GEN_E_SURFACE_CAPACITY" {
		t.Fatalf("超出极区单带的固定设施应在接线前失败：%v", err)
	}
	if machine.a.x != 35 || tail.a.x != 300 {
		t.Fatal("容量预检移动了已有实体")
	}
	window := *layout
	window.polarRoot = true
	request.SurfaceLayout = &window
	if err := b.preflightFlySingleBand(request); err != nil {
		t.Fatalf("原生窗口应使用自己的放置规则：%v", err)
	}
}
