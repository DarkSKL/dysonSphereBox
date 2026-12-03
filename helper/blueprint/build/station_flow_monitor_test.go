package build_test

// 文件职责：回归物流塔外供监测器的挂载和紧凑摆位。
// 使用：从原版量化请求运行公开生成入口；边界：保留完整终检，离线核对蓝图。

import (
	"context"
	"strings"
	"testing"
	"time"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/quant"
)

// TestPlanarStationFlowMonitors 职责：证明两种平面塔都能交付带外供监测的完整蓝图；使用：生成工作流回归；边界：只验收所请求的塔类型和平面坐标。
func TestPlanarStationFlowMonitors(t *testing.T) {
	ctx := context.Background()
	data, err := quant.LoadVanillaDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := quant.Solve(ctx, quant.Request{
		Dataset: "Vanilla",
		Targets: []quant.Target{{ItemID: 1121, RatePerMinute: 120}},
		Scheme: quant.Scheme{
			ItemRecipeChoices: map[string]int{"重氢": 1},
			SchemeForRecipe:   make([]quant.RecipeScheme, len(data.Recipes)),
		},
		Settings: quant.Settings{StackResearchLab: 7},
	})
	if err != nil {
		t.Fatal(err)
	}
	power := true
	req := build.Request{
		Plan: plan, Density: "standard",
		Setting: build.Setting{
			MaxMachineInALine: 19, BeltLv: 2, InserterLv: 2, MaxLays: 7,
			NeedPower: &power, EnableFlowMonitor: true, StationInputPilerLevel: 3,
			MergeType: 2, BlockWidthLimit: 43,
		},
		SurfaceLayout: &build.SurfaceLayout{Mode: "planar", GridSegment: 200, ExpandAdjacent: true},
	}
	for _, tc := range []struct {
		name  string
		mode  int
		tower int16
		other int16
	}{
		{"planetary", 3, 2103, 2104},
		{"interstellar", 4, 2104, 2103},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			request := req
			request.Mode = tc.mode
			result, err := build.Generate(ctx, request)
			if err != nil {
				first, _, _ := strings.Cut(err.Error(), "\n")
				t.Fatal(first)
			}
			doc, err := blueprint.Decode(result.Blueprint, true)
			if err != nil {
				t.Fatal(err)
			}
			counts := doc.Summary.ItemCounts
			if !doc.ChecksumValid || result.SurfacePlan != nil || counts[tc.tower] == 0 || counts[tc.other] != 0 || counts[2030] == 0 {
				t.Fatalf("平面塔、监测器或坐标模式与请求不符，实体为 %v", counts)
			}
			if result.RuleAudit == nil || result.RuleAudit.CoordinateSpace != "equatorial-tangent" {
				t.Fatal("终检缺少平面几何证明")
			}
			for _, check := range result.LogisticsSummary.Checks {
				if check.RuleID == "final-flow-monitor-coverage" && check.Status == "passed" {
					return
				}
			}
			t.Fatal("终检缺少外供与机器物料的监测覆盖证明")
		})
	}
}

// TestMonitoredStationKeepsCompactSupply 职责：验证合法共享入口加入后，紧凑的独立入口仍能获选。
// 使用：公开普通塔工作流回归；边界：限制实际编码面积，监测覆盖仍由终检证明。
func TestMonitoredStationKeepsCompactSupply(t *testing.T) {
	ctx := context.Background()
	data, err := quant.LoadVanillaDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	power := true
	for _, tc := range []struct {
		name                  string
		mode, inserter, piler int
		target                quant.Target
		raw                   map[string]bool
		recipe                quant.RecipeScheme
		maxArea               float64
	}{
		{
			name: "反物质胶囊", mode: 3, inserter: 2, piler: 1,
			target:  quant.Target{ItemID: 1608, RatePerMinute: 60},
			raw:     map[string]bool{"反物质": true, "氢": true, "等离子胶囊": true, "粒子容器": true},
			recipe:  quant.RecipeScheme{Building: 3, IncreasePoints: 2, ProductionMode: 2},
			maxArea: 506,
		},
		{
			name: "有机晶体", mode: 4, inserter: 3, piler: 3,
			target:  quant.Target{ItemID: 1117, RatePerMinute: 240},
			raw:     map[string]bool{"塑料": true, "水": true, "精炼油": true},
			recipe:  quant.RecipeScheme{Building: 1, IncreasePoints: 2, ProductionMode: 1},
			maxArea: 1118,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			configs := make([]quant.RecipeScheme, len(data.Recipes))
			configs[data.Choices[tc.name][0]] = tc.recipe
			plan, err := quant.Solve(ctx, quant.Request{
				Dataset: "Vanilla", Targets: []quant.Target{tc.target},
				Scheme:   quant.Scheme{ItemRecipeChoices: map[string]int{tc.name: 1}, SchemeForRecipe: configs},
				Settings: quant.Settings{StackResearchLab: 2, MineralizeList: tc.raw},
			})
			if err != nil {
				t.Fatal(err)
			}
			result, err := build.Generate(ctx, build.Request{
				Plan: plan, Mode: tc.mode, Density: "standard",
				Setting: build.Setting{
					BeltLv: 3, InserterLv: tc.inserter, MaxLays: 2, StationInputPilerLevel: tc.piler,
					NeedPower: &power, EnableFlowMonitor: true,
				},
				SurfaceLayout: &build.SurfaceLayout{Mode: "autoTropic", GridSegment: 200, ExpandAdjacent: true},
			})
			if err != nil {
				t.Fatal(err)
			}
			if area := result.LogisticsSummary.Metrics.EnvelopeArea; area > tc.maxArea {
				t.Fatalf("编码面积 %.0f 格超过已验证的紧凑布局 %.0f 格", area, tc.maxArea)
			}
			for _, check := range result.LogisticsSummary.Checks {
				if check.RuleID == "final-flow-monitor-coverage" && check.Status == "passed" {
					return
				}
			}
			t.Fatal("终检缺少流速监测覆盖证明")
		})
	}
}
