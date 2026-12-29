package build_test

// 文件职责：对原版真实量化方案执行生成、终检和严格解码；边界：只验证静态实体及交付份额，不能代替游戏运行测试。

import (
	"math"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	core "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/factory"
	"DysonSphereBox/helper/quant"
)

// TestOptimizedLayouts 验证密铺短排、直递容量回退、周期共轨及塔回收，保持机器与目标输入不变。
func TestOptimizedLayouts(t *testing.T) {
	dataset, err := quant.LoadDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		item, mode int
		rate       float64
		dense      bool
		external   []int
		byproduct  int
		leftover   float64
	}{
		{"单机晶格硅", 1113, 1, 60, true, []int{1013}, 0, 0},
		{"多排制造台串供", 2303, 1, 60, true, []int{1101, 1301, 1201}, 0, 0},
		{"四机采矿机", 2301, 1, 60, true, []int{1101, 1301, 1202, 1201}, 0, 0},
		{"钢材行星塔直递", 1103, 3, 60, false, nil, 0, 0},
		{"钢材星际塔拆排", 1103, 4, 121, true, nil, 0, 0},
		{"周期共轨", 1405, 3, 60, true, nil, 0, 0},
		{"多个副产物出口", 1801, 3, 60, true, nil, 1114, 600},
		{"源塔口被堵", 5002, 3, 1, true, nil, 1120, 30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if testing.Short() && (tc.item == 5002 || tc.item == 1801) {
				t.Skip("完整塔回收回归")
			}
			digits, weight, self, power := 2, 1., false, true
			planRequest := quant.Request{
				Dataset: "Vanilla", Targets: []quant.Target{{ItemID: tc.item, RatePerMinute: tc.rate}},
				Settings: quant.Settings{FixedNum: &digits, StackResearchLab: 3, ProliferateItself: &self, MineralizeList: map[string]bool{}},
				Scheme:   quant.Scheme{CostWeight: quant.CostWeight{Space: &weight}, ItemRecipeChoices: map[string]int{}, SchemeForRecipe: make([]quant.RecipeScheme, len(dataset.Recipes))},
			}
			for _, id := range tc.external {
				planRequest.Settings.MineralizeList[dataset.ByID[id].Name] = true
			}
			if tc.item == 1113 {
				// 指定晶格硅直炼，避免配方表顺序变化后改测普通熔炼。
				name := dataset.ByID[tc.item].Name
				for n, ix := range dataset.Choices[name] {
					if dataset.Recipes[ix].ID == 62 {
						planRequest.Scheme.ItemRecipeChoices[name] = n + 1
					}
				}
				if planRequest.Scheme.ItemRecipeChoices[name] == 0 {
					t.Fatal("缺少配方 62")
				}
			}
			plan, err := quant.Solve(t.Context(), planRequest)
			if err != nil {
				t.Fatal(err)
			}
			req := build.Request{
				Plan: plan, Name: tc.name, Mode: tc.mode, Density: "standard", CandidateConcurrency: 1,
				Setting:       factory.NormalizeCurrentLayoutSetting(build.Setting{BeltLv: 1, InserterLv: 1, MaxLays: 3, NeedPower: &power}),
				SurfaceLayout: &build.SurfaceLayout{Mode: "autoTropic", GridSegment: 200, ExpandAdjacent: true},
			}
			if tc.dense {
				req.Density = "dense"
				req.SurfaceLayout.Mode = "explicitTropic"
				req.SurfaceLayout.LatitudeZone = "equator"
			}
			result, err := build.Generate(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			if result.SourcePlanID != plan.PlanID || result.LogisticsSummary == nil || result.RuleAudit == nil {
				t.Fatal("未保留量化身份或完整终检")
			}
			doc, err := blueprint.Decode(result.Blueprint, true)
			if err != nil {
				t.Fatal(err)
			}
			if !doc.ChecksumValid || result.BuildingCount != len(doc.Buildings) {
				t.Fatal("解码校验或实体数量不一致")
			}
			entities := make(map[int]blueprint.Building, len(doc.Buildings))
			machines := 0
			for _, record := range doc.Buildings {
				entities[int(record.Index)] = record
				if record.RecipeID > 0 {
					machines++
				}
			}
			if machines != plan.MachineCount {
				t.Fatalf("生产设备 %d，量化要求 %d", machines, plan.MachineCount)
			}
			if len(tc.external) > 0 {
				m := result.LogisticsSummary.Metrics
				if !core.LayoutShapeAccepted(m) || plan.MachineCount == 1 && m.EnvelopeAspectRatio > 2.5 {
					t.Fatalf("短排未保留物理比例约束 %v", m.EnvelopeAspectRatio)
				}
			}
			if tc.item == 2303 {
				// 两排制造台同时取铁块和电路板；齿轮满载需两条带，不能为减少入口而超载。
				inputs := map[int]float64{}
				for _, port := range result.LogisticsSummary.ExternalPorts {
					if port.Kind == "external-input" {
						inputs[port.BuildingIndex] += port.RatePerMinute
					}
				}
				if len(inputs) != 4 {
					t.Fatalf("外供入口 %d，应为 4", len(inputs))
				}
				for index, rate := range inputs {
					if rate > 360+1e-6 || entities[index].ItemID != 2001 {
						t.Fatalf("入口 %d 非一级带或超载 %g", index, rate)
					}
				}
				for _, record := range doc.Buildings {
					if record.ItemID == 2020 {
						t.Fatal("整排串供仍有分流器")
					}
				}
			}
			if tc.item == 1405 && (result.DensityReport == nil || !result.DensityReport.Applied) {
				t.Fatal("缺少周期组密铺来源")
			}
			output, leftover := 0., 0.
			used := make(map[int]bool)
			for _, port := range result.LogisticsSummary.ExternalPorts {
				record, exists := entities[port.BuildingIndex]
				if !exists || port.RatePerMinute <= 0 {
					t.Fatalf("端口缺少真实实体或正流量 %+v", port)
				}
				if port.Kind == "target-output" && port.ItemID == tc.item {
					output += port.RatePerMinute
				}
				if port.Kind == "leftover" && port.ItemID == tc.byproduct {
					// 黑盒塔直接通过供货库存外运，普通塔需要独立的开放回收带。
					if record.ItemID == 2103 || record.ItemID == 2104 {
						matched := false
						for slot := 0; slot < 5 && slot*6+1 < len(record.Parameters); slot++ {
							matched = matched || int(record.Parameters[slot*6]) == tc.byproduct && record.Parameters[slot*6+1] == 1
						}
						if !matched {
							t.Fatal("副产物没有对应的塔供货库存")
						}
					} else {
						if record.ItemID < 2001 || record.ItemID > 2003 || record.OutputObjIdx >= 0 || used[port.BuildingIndex] || len(record.Parameters) < 1 || int(record.Parameters[0]) != tc.byproduct {
							t.Fatal("副产物没有匹配物品的独立开放带末端")
						}
						used[port.BuildingIndex] = true
					}
					leftover += port.RatePerMinute
				}
			}
			if math.Abs(output-tc.rate) > 1e-6 || math.Abs(leftover-tc.leftover) > 1e-6 {
				t.Fatalf("交付 %.6f，回收 %.6f，期望 %.6f / %.6f", output, leftover, tc.rate, tc.leftover)
			}
		})
	}
}
