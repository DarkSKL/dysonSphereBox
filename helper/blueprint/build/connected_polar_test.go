package build_test

// 文件职责：回归极区直连的机器行排向和北缘锚点。使用：从量化到严格解码的公开入口。
// 边界：复现原样本的选择和设置，验证发布结果的数值证据。

import (
	"context"
	"strings"
	"testing"
	"time"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/quant"
)

// TestConnectedPolarEdgeSingleRow 职责：复现种子20261203的第56例；使用：直连球面生成回归。
// 边界：按原机器、物料、监测器和供电配置验证实际长宽比及选区。
func TestConnectedPolarEdgeSingleRow(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	data, err := quant.LoadVanillaDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	recipes := make([]quant.RecipeScheme, len(data.Recipes))
	recipes[data.RecipeByID[62]] = quant.RecipeScheme{Building: 3}
	plan, err := quant.Solve(ctx, quant.Request{
		Dataset: "Vanilla",
		Targets: []quant.Target{{ItemID: 1113, RatePerMinute: 24}},
		Scheme: quant.Scheme{
			ItemRecipeChoices: map[string]int{"晶格硅": 2},
			SchemeForRecipe:   recipes,
		},
		Settings: quant.Settings{StackResearchLab: 10, MineralizeList: map[string]bool{"分形硅石": true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.MachineCount != 1 || len(plan.Productions) != 1 || plan.Productions[0].MachineID != 2318 {
		t.Fatalf("量化设备与样本不一致：%+v", plan.Productions)
	}
	power := true
	zone := "ring5-south-north"
	result, err := build.Generate(ctx, build.Request{
		Plan: plan, Mode: 1, Density: "dense",
		Setting:       build.Setting{BeltLv: 3, InserterLv: 4, MaxLays: 10, NeedPower: &power, EnableFlowMonitor: true},
		SurfaceLayout: &build.SurfaceLayout{Mode: "explicitTropic", GridSegment: 200, LatitudeZone: zone, ExpandAdjacent: true},
	})
	if err != nil {
		first, _, _ := strings.Cut(err.Error(), "\n")
		t.Fatal(first)
	}
	surface := result.SurfacePlan
	if surface == nil || surface.Mode != "explicitTropic" || surface.LatitudeZone != zone || surface.GridSegment != 200 {
		t.Fatalf("原生选区与请求不符：%+v", surface)
	}
	for _, option := range build.DensityLatitudeOptions() {
		if option.Value == zone {
			north := (option.LatitudeHigh - .18) / .36
			edgeGap := north - float64(surface.AnchorLatitudeGrid+surface.LayoutHeight-1)
			if edgeGap < -1e-6 || edgeGap > 4+1e-6 {
				t.Fatalf("最终纬向包络偏离所选北边缘：%.3f 格", edgeGap)
			}
			break
		}
	}
	if result.LogisticsSummary == nil {
		t.Fatal("缺少直连物流和实际包络度量")
	}
	aspect := result.LogisticsSummary.Metrics.EnvelopeAspectRatio
	if !(aspect >= 1 && aspect <= 2.5) {
		t.Fatalf("实际长宽比 %.3f 超出原验收范围", aspect)
	}
	doc, err := blueprint.Decode(result.Blueprint, true)
	if err != nil {
		t.Fatal(err)
	}
	counts := doc.Summary.ItemCounts
	if !doc.ChecksumValid || counts[2318] != 1 || counts[2030] < 2 || counts[2201] == 0 ||
		counts[2103]+counts[2104]+counts[2107] != 0 {
		t.Fatalf("直连实体、监测器或供电与请求不符：%v", counts)
	}
}

// TestConnectedPolarNorthEdgeExpanded 职责：复现种子20261203的第14例；使用：邻带首选、北缘装箱和编码包络回归。
// 边界：按原产量、缓存、带臂等级和纬区验证公开生成入口及严格解码。
func TestConnectedPolarNorthEdgeExpanded(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	data, err := quant.LoadVanillaDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	recipes := make([]quant.RecipeScheme, len(data.Recipes))
	recipes[data.RecipeByID[106]] = quant.RecipeScheme{Building: 3, IncreasePoints: 4, ProductionMode: 1}
	plan, err := quant.Solve(ctx, quant.Request{
		Dataset: "Vanilla",
		Targets: []quant.Target{{ItemID: 1141, RatePerMinute: 240}, {ItemID: 6001, RatePerMinute: 240}},
		Scheme: quant.Scheme{
			ItemRecipeChoices: map[string]int{data.ByID[1141].Name: 1, data.ByID[6001].Name: 1},
			SchemeForRecipe:   recipes,
		},
		Settings: quant.Settings{
			StackResearchLab: 7,
			MineralizeList:   map[string]bool{"煤矿": true, "电路板": true, "磁线圈": true},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.MachineCount != 22 {
		t.Fatalf("量化设备与样本不一致：得到 %d 台", plan.MachineCount)
	}
	power := true
	const zone = "ring5-north-north"
	result, err := build.Generate(ctx, build.Request{
		Plan: plan, Mode: 1, Density: "dense",
		Setting:       build.Setting{BeltLv: 1, InserterLv: 1, MaxLays: 7, NeedPower: &power, EnableIntermediateBuffer: true},
		SurfaceLayout: &build.SurfaceLayout{Mode: "explicitTropic", GridSegment: 200, LatitudeZone: zone, ExpandAdjacent: true},
	})
	if err != nil {
		first, _, _ := strings.Cut(err.Error(), "\n")
		t.Fatal(first)
	}
	surface := result.SurfacePlan
	if surface == nil || surface.LatitudeZone != zone || surface.Mode != "explicitTropic" || len(surface.Bands) < 2 {
		t.Fatalf("北缘原生区域与请求不符：%+v", surface)
	}
	last := surface.Bands[len(surface.Bands)-1].MaxLatitudeGrid
	for _, option := range build.DensityLatitudeOptions() {
		if option.Value == zone {
			north := (option.LatitudeHigh - .18) / .36
			if gap := north - float64(last); gap < -1e-6 || gap > 4+1e-6 {
				t.Fatalf("实际纬向包络偏离北边缘 %.3f 格", gap)
			}
			break
		}
	}
	if result.LogisticsSummary == nil {
		t.Fatal("缺少直连物流和实际包络度量")
	}
	aspect := result.LogisticsSummary.Metrics.EnvelopeAspectRatio
	if !(aspect >= 1 && aspect <= 2.5) {
		t.Fatalf("实际长宽比 %.3f 超出原验收范围", aspect)
	}
	doc, err := blueprint.Decode(result.Blueprint, true)
	if err != nil {
		t.Fatal(err)
	}
	counts := doc.Summary.ItemCounts
	if !doc.ChecksumValid || len(doc.Areas) != len(surface.Bands) || counts[2101] == 0 || counts[2106] == 0 ||
		counts[2201] == 0 || counts[2103]+counts[2104]+counts[2107] != 0 {
		t.Fatalf("北缘蓝图的区域、缓存、供电或直连实体异常：%v", counts)
	}
}
