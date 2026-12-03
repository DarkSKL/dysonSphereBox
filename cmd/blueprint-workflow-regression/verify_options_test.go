package main

// 文件职责：对真实可选设施和已编码参数增加回归覆盖。使用：独立运行回归工具包测试。边界：只生成少量固定小型产线，篡改只作用在解码副本。

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/quant"
)

// TestVerifyGeneratedOptions 职责：覆盖供电、交付监测、配送箱与缓存、流体旁路、喷涂和翘曲器。使用：以真实生成及解码结果核对。边界：每个子例只生成一次。
func TestVerifyGeneratedOptions(t *testing.T) {
	dataset, err := quant.LoadVanillaDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	noPower := false
	cases := []struct {
		name    string
		mode    int
		target  int
		setting build.Setting
		spray   bool
	}{
		{"powered-delivery-monitor", 1, 1201, build.Setting{EnableFlowMonitor: true}, false},
		{"distributor-buffer", 2, 1201, build.Setting{NeedPower: &noPower, EnableIntermediateBuffer: true, RequestStationWarpers: true}, false},
		{"fluid-buffer", 4, 1114, build.Setting{NeedPower: &noPower, EnableIntermediateBuffer: true, StationInputPilerLevel: 3}, false},
		{"spray-and-warpers", 4, 1201, build.Setting{NeedPower: &noPower, RequestStationWarpers: true}, true},
		{"warper-business", 4, 1210, build.Setting{NeedPower: &noPower, RequestStationWarpers: true}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			request := quant.Request{Dataset: "Vanilla", Targets: []quant.Target{{ItemID: c.target, RatePerMinute: 10}}}
			if c.spray {
				request.Scheme.SchemeForRecipe = make([]quant.RecipeScheme, len(dataset.Recipes))
				for i, recipe := range dataset.Recipes {
					if slices.Contains(recipe.Results, 1201) && recipe.Proliferator&2 != 0 {
						request.Scheme.SchemeForRecipe[i] = quant.RecipeScheme{ProductionMode: 2, IncreasePoints: 4}
					}
					if slices.Contains(recipe.Results, 1101) && recipe.Proliferator&1 != 0 {
						request.Scheme.SchemeForRecipe[i] = quant.RecipeScheme{ProductionMode: 1, IncreasePoints: 2}
					}
				}
				request.Settings.MineralizeList = map[string]bool{dataset.ByID[1142].Name: true, dataset.ByID[1143].Name: true}
			}
			if c.target == 1210 {
				request.Settings.MineralizeList = map[string]bool{}
				for _, recipe := range dataset.Recipes {
					if slices.Contains(recipe.Results, 1210) {
						for _, item := range recipe.Items {
							request.Settings.MineralizeList[dataset.ByID[item].Name] = true
						}
					}
				}
			}
			plan, err := quant.Solve(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			c.setting.BeltLv, c.setting.InserterLv = 3, 4
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			result, err := build.Generate(ctx, build.Request{Plan: plan, Mode: c.mode, Setting: c.setting, CandidateConcurrency: 1})
			if err != nil {
				t.Fatal(err)
			}
			row := caseResult{Case: caseInput{Mode: c.mode, Setting: c.setting}}
			if err := verifyPublishedBlueprint(plan, result, &row); err != nil {
				t.Fatal(err)
			}
			document, err := blueprint.Decode(result.Blueprint, true)
			if err != nil {
				t.Fatal(err)
			}
			checkTamper := func(want string, mutate func([]blueprint.Building)) {
				t.Helper()
				buildings := slices.Clone(document.Buildings)
				mutate(buildings)
				edited := row
				if err := verifyOptions(plan, result, buildings, &edited); err == nil || !strings.Contains(err.Error(), want) {
					t.Fatalf("期望 %q 验收失败，得到 %v", want, err)
				}
			}
			options := row.Options
			switch c.name {
			case "powered-delivery-monitor":
				if options.PowerPoles == 0 || options.PowerNetworks != 1 || options.FlowMonitors == 0 || options.DeliveryRateMonitors != 1 {
					t.Fatalf("缺少供电或交付监测证据：%+v", options)
				}
				checkTamper("一分钟期望", func(buildings []blueprint.Building) {
					for i, record := range buildings {
						if record.ItemID == 2030 && len(record.Parameters) != 0 {
							buildings[i].Parameters = slices.Clone(record.Parameters)
							buildings[i].Parameters[2]++
							return
						}
					}
				})
				checkTamper("缺少独立的一分钟期望", func(buildings []blueprint.Building) {
					for i, record := range buildings {
						if record.ItemID == 2030 && len(record.Parameters) != 0 {
							buildings[i].Parameters = nil
							return
						}
					}
				})
				edited := row
				edited.Case.Setting.NeedPower = &noPower
				if err := verifyOptions(plan, result, document.Buildings, &edited); err == nil || !strings.Contains(err.Error(), "供电开关") {
					t.Fatalf("关闭供电却保留电力设施，得到 %v", err)
				}
			case "distributor-buffer":
				if options.DistributorBoxes == 0 || options.BufferBoxes != 2 || options.BufferTanks != 0 ||
					options.DedicatedWarperSlots != 0 || options.PowerPoles != 0 || options.FlowMonitors != 0 {
					t.Fatalf("配送箱和中转箱分类异常：%+v", options)
				}
				edited := row
				edited.Case.Setting.EnableIntermediateBuffer = false
				if err := verifyOptions(plan, result, document.Buildings, &edited); err == nil || !strings.Contains(err.Error(), "中转缓存关闭") {
					t.Fatalf("关闭缓存却保留旁路，得到 %v", err)
				}
			case "fluid-buffer":
				if options.BufferTanks != 2 || options.BufferBoxes != 0 || options.StackedFeedTowers != 0 {
					t.Fatalf("联产流体旁路计数异常：%+v", options)
				}
				checkTamper("溢流/回补", func(buildings []blueprint.Building) {
					for i, record := range buildings {
						if record.ItemID == 2106 {
							buildings[i].Parameters = []int32{1, 0}
							return
						}
					}
				})
				checkTamper("缺少专用进料证明", func(buildings []blueprint.Building) {
					for i, record := range buildings {
						if record.ItemID == 2104 {
							buildings[i].Parameters = slices.Clone(record.Parameters)
							buildings[i].Parameters[328] = 3
							return
						}
					}
				})
			case "spray-and-warpers":
				if options.Coaters == 0 || len(options.SprayedLines) != 2 ||
					options.SprayedLines[0].Mode != 1 || options.SprayedLines[0].DoseItemID != 1142 ||
					options.SprayedLines[1].Mode != 2 || options.SprayedLines[1].DoseItemID != 1143 ||
					options.DedicatedWarperSlots == 0 || options.DedicatedWarperSlots != options.RemoteStations {
					t.Fatalf("喷涂或专用翘曲器槽证据不符：%+v", options)
				}
				checkTamper("喷涂模式参数", func(buildings []blueprint.Building) {
					for i, record := range buildings {
						if record.RecipeID > 0 && len(record.Parameters) == 1 && record.Parameters[0] == 1 {
							buildings[i].Parameters = []int32{0}
							return
						}
					}
				})
			case "warper-business":
				if options.ReusedWarperSlots == 0 || options.RemoteStations != options.ReusedWarperSlots+options.DedicatedWarperSlots {
					t.Fatalf("翘曲器业务槽复用证据不符：%+v", options)
				}
				checkTamper("翘曲器补给", func(buildings []blueprint.Building) {
					for i, record := range buildings {
						if record.ItemID != 2104 {
							continue
						}
						for slot := 0; slot < 5; slot++ {
							base := slot * 6
							if record.Parameters[base] == 1210 && record.Parameters[base+1] != 0 {
								buildings[i].Parameters = slices.Clone(record.Parameters)
								buildings[i].Parameters[base+3] = 1
								return
							}
						}
					}
				})
			}
		})
	}
}
