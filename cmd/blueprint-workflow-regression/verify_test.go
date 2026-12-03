package main

// 文件职责：用小型真实生成结果验证发布验收和失败分支。使用：独立运行回归工具包测试。边界：固定小产线，不运行批量矩阵。

import (
	"context"
	"strings"
	"testing"
	"time"

	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/quant"
)

// TestVerifyPublishedBlueprint 职责：回归公开模式、坐标域和密度分支。使用：以同一齿轮产线重放。边界：每种配置只生成一次，后续篡改只修改结果副本。
func TestVerifyPublishedBlueprint(t *testing.T) {
	plan, err := quant.Solve(context.Background(), quant.Request{
		Dataset: "Vanilla", Targets: []quant.Target{{ItemID: 1201, RatePerMinute: 10}},
	})
	if err != nil {
		t.Fatal(err)
	}
	noPower := false
	cases := []struct {
		name     string
		input    caseInput
		towers   int
		hasFly   bool
		minAreas int
	}{
		{name: "connected-planar-default", input: caseInput{Mode: 1}, minAreas: 1},
		{name: "distributor-south", input: caseInput{Mode: 2, Density: "standard",
			Surface: build.SurfaceLayout{Mode: "autoTropic", LatitudeZone: "ring2-south-center"}}, hasFly: true, minAreas: 1},
		{name: "planetary-station-auto", input: caseInput{Mode: 3, Density: "standard",
			Surface: build.SurfaceLayout{Mode: "autoTropic", GridSegment: 200, ExpandAdjacent: true}}, towers: 1, minAreas: 1},
		{name: "interstellar-station-equator", input: caseInput{Mode: 4, Density: "dense",
			Surface: build.SurfaceLayout{Mode: "explicitTropic", LatitudeZone: "equator", GridSegment: 200, ExpandAdjacent: true}}, towers: 1, minAreas: 1},
		{name: "distributor-polar", input: caseInput{Mode: 2, Density: "dense",
			Surface: build.SurfaceLayout{Mode: "explicitTropic", LatitudeZone: "ring5-north-center", ExpandAdjacent: true}}, hasFly: true, minAreas: 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			input := c.input
			input.Setting.NeedPower = &noPower
			result, err := build.Generate(ctx, build.Request{
				Plan: plan, Mode: input.Mode, Density: input.Density, Setting: input.Setting,
				SurfaceLayout: &input.Surface, CandidateConcurrency: 1,
			})
			if err != nil {
				t.Fatal(err)
			}
			row := caseResult{Case: input}
			if err := verifyPublishedBlueprint(plan, result, &row); err != nil {
				t.Fatal(err)
			}
			if row.TowerCount != c.towers || (row.DistributorCount > 0) != c.hasFly ||
				row.AreaCount < c.minAreas || row.VerifiedMachines != plan.MachineCount {
				t.Fatalf("验收计数异常：塔=%d，配送器=%d，区域=%d，制造设备=%d", row.TowerCount, row.DistributorCount, row.AreaCount, row.VerifiedMachines)
			}
			grid := row.GridLayout
			if grid == nil || len(grid.Areas) != row.AreaCount || grid.ProjectedAreaGrid2 != int(row.OccupiedAreaGrid2) ||
				grid.RectangleUtilization <= 0 || grid.RectangleUtilization > 1 ||
				row.ShapeAccepted == nil || !*row.ShapeAccepted || row.ShapeAspectLimit < row.EnvelopeAspectRatio {
				t.Fatalf("缺少有效的格网面积或形状验收：%+v，比例 %.3f，上限 %.3f", grid, row.EnvelopeAspectRatio, row.ShapeAspectLimit)
			}
			if len(row.ProductionRates) != len(plan.Productions) || row.BoundaryRates["target-output"][1201] != 10 ||
				row.BoundaryRates["external-input"][1001] != 10 {
				t.Fatalf("缺少额定配置产能或真实边界速率：%+v，%+v", row.ProductionRates, row.BoundaryRates)
			}
			if row.SurfacePlan == nil {
				if row.CoordinateSpace != "equatorial-tangent" {
					t.Fatalf("平面坐标域为 %q", row.CoordinateSpace)
				}
			} else if row.CoordinateSpace != "planet-surface" || row.SurfacePlan.LatitudeZone != input.Surface.LatitudeZone {
				t.Fatalf("球面坐标域或选区错误：%q，%q", row.CoordinateSpace, row.SurfacePlan.LatitudeZone)
			}

			reject := func(name, want string, editedInput caseInput, editedResult build.Result) {
				t.Run(name, func(t *testing.T) {
					row := caseResult{Case: editedInput}
					if err := verifyPublishedBlueprint(plan, editedResult, &row); err == nil || !strings.Contains(err.Error(), want) {
						t.Fatalf("期待 %q 验收失败，得到 %v", want, err)
					}
				})
			}
			switch c.name {
			case "connected-planar-default":
				edited := result
				audit := *result.RuleAudit
				audit.Checks = append([]build.LogisticsCheck(nil), audit.Checks...)
				for i := range audit.Checks {
					if audit.Checks[i].RuleID == "station-spacing-ports" {
						audit.Checks[i].Status = "unverified"
					}
				}
				edited.RuleAudit = &audit
				reject("missing-hard-proof", "station-spacing-ports", input, edited)
				wrongSpace := input
				wrongSpace.Surface.Mode = "autoTropic"
				reject("wrong-coordinate-space", "坐标域", wrongSpace, result)
				logistics := *result.LogisticsSummary
				logistics.Lanes = append([]build.TransportLane(nil), logistics.Lanes...)
				for i := range logistics.Lanes {
					if logistics.Lanes[i].FlowKind == "internal" {
						logistics.Lanes[i].InternalConnected = false
					}
				}
				edited = result
				edited.LogisticsSummary = &logistics
				reject("disconnected-internal-lane", "缺少实体接通证明", input, edited)
				edited = result
				edited.Blueprint = result.Blueprint[:len(result.Blueprint)-1] + "z"
				reject("modified-blueprint", "校验", input, edited)
				edited = result
				statistics := *result.Statistics
				space := *statistics.Space
				space.OccupiedAreaGrid2++
				statistics.Space = &space
				logistics = *result.LogisticsSummary
				logistics.Metrics.FootprintArea++
				edited.Statistics, edited.LogisticsSummary = &statistics, &logistics
				reject("false-reported-footprint", "复算的投影面积", input, edited)
				edited = result
				logistics = *result.LogisticsSummary
				logistics.Metrics.EnvelopeAspectRatio = row.ShapeAspectLimit + 1
				edited.LogisticsSummary = &logistics
				reject("shape-over-limit", "形状上限", input, edited)
				edited = result
				logistics = *result.LogisticsSummary
				logistics.ExternalPorts = append([]build.BoundaryPort(nil), logistics.ExternalPorts...)
				logistics.ExternalPorts[0].RatePerMinute /= 2
				edited.LogisticsSummary = &logistics
				reject("boundary-rate-loss", "份额不守恒", input, edited)
			case "distributor-south":
				wrongZone := input
				wrongZone.Surface.LatitudeZone = "ring2-north-center"
				reject("wrong-hemisphere", "球面计划", wrongZone, result)
				edited := result
				surface := *result.SurfacePlan
				surface.Bands = append([]build.SurfaceBandPlan(nil), surface.Bands...)
				surface.Bands[0].BuildingCount--
				edited.SurfacePlan = &surface
				reject("wrong-area-building-count", "建筑归属", input, edited)
			case "planetary-station-auto":
				wrongTower := input
				wrongTower.Mode = 4
				reject("wrong-tower-type", "塔原型", wrongTower, result)
				unsupportedMode := input
				unsupportedMode.Mode = 5
				reject("internal-mode", "公开生成接口", unsupportedMode, result)
			case "interstellar-station-equator":
				edited := result
				density := *result.DensityReport
				density.BlueprintSHA256 = strings.Repeat("0", 64)
				edited.DensityReport = &density
				reject("mismatched-density-blueprint", "密度报告", input, edited)
			case "distributor-polar":
				if row.DensityApplied == nil || *row.DensityApplied {
					t.Fatal("单机产线密铺应允许 Applied=false")
				}
				if grid.Areas[1].ProjectedAreaGrid2 != 0 || grid.EnvelopeHeightGrid <= grid.Areas[0].EncodedHeightGrid {
					t.Fatalf("根坐标跨纬带或空过渡区统计错误：%+v", grid)
				}
				edited := result
				surface := *result.SurfacePlan
				surface.Bands = append([]build.SurfaceBandPlan(nil), surface.Bands...)
				surface.Bands[1].LongitudeSegments++
				edited.SurfacePlan = &surface
				reject("wrong-native-band-width", "球面区域", input, edited)
			}
		})
	}
}
