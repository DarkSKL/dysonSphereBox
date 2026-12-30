package blueprint

// 文件职责：提供量化、蓝图布局的默认值和结果投影。使用：主控工具适配。边界：不运行工作流或写入文件。

import (
	agentToolkit "DysonSphereBox/agent/toolkit"
	"DysonSphereBox/helper/blueprint/build"
	factoryContract "DysonSphereBox/helper/factory/contract"
	"DysonSphereBox/helper/quant"
	"fmt"
	"strings"
)

// StatusError 职责：将 factory 服务状态转换为中文错误。
// 使用：Solve/Generate/ReadBlueprintChunk 响应检查；边界：OK 或空 code 视为成功。
func StatusError(status factoryContract.Status) error {
	if status.Code == "" || status.Code == "OK" {
		return nil
	}
	message := strings.TrimSpace(status.Message)
	if message == "" {
		message = "业务处理失败"
	}
	if suggestion := strings.TrimSpace(status.Suggestion); suggestion != "" && !strings.Contains(message, suggestion) {
		message += "；建议：" + suggestion
	}
	return fmt.Errorf("%s（%s）", message, status.Code)
}

// DefaultSolveRequest 职责：构造与工作台默认一致的量化请求。
// 使用：solve_production；边界：固定原版数据集、默认显示精度 2、研究站堆叠 3、自动球面成本权重。
func DefaultSolveRequest(targets []quant.Target, dataset *quant.Dataset) quant.Request {
	fixedNum := 2
	proliferate := false
	space := 1.0
	schemes := make([]quant.RecipeScheme, len(dataset.Recipes))
	return quant.Request{
		Targets: targets,
		Dataset: "Vanilla",
		Scheme: quant.Scheme{
			ItemRecipeChoices: map[string]int{},
			SchemeForRecipe:   schemes,
			CostWeight:        quant.CostWeight{Space: &space, Power: 0},
		},
		Settings: quant.Settings{
			FixedNum:          &fixedNum,
			StackResearchLab:  3,
			ProliferateItself: &proliferate,
			MineralizeList:    map[string]bool{},
		},
	}
}

// DefaultSetting 职责：返回工作台默认布局参数。
// 使用：start_blueprint_generation；边界：自动球面模式省略平面专属参数，混带固定关闭。
func DefaultSetting() build.Setting {
	needPower := true
	mix2 := false
	return build.Setting{
		BeltLv:                   1,
		InserterLv:               1,
		MaxLays:                  3,
		NeedPower:                &needPower,
		EnableFlowMonitor:        false,
		EnableIntermediateBuffer: false,
		RequestStationWarpers:    false,
		UseMixed:                 false,
		Mix2:                     &mix2,
		NeedCoaterNet:            false,
	}
}

// DefaultSurface 职责：返回工作台默认球面布局参数。
// 使用：start_blueprint_generation；边界：dense 固定使用赤道选区，普通密度自动纬圈。
func DefaultSurface(density string) *build.SurfaceLayout {
	if density == "dense" {
		return &build.SurfaceLayout{
			Mode: "explicitTropic", GridSegment: 200, LatitudeGridIndex: 0, ExpandAdjacent: true, LatitudeZone: "equator",
		}
	}
	return &build.SurfaceLayout{Mode: "autoTropic", GridSegment: 200, LatitudeGridIndex: 0, ExpandAdjacent: true}
}

// SummarizePlan 职责：将量化结果裁剪为工具摘要。
// 使用：solve_production 返回；边界：不返回完整 plan，生产列表最多 40 条、原料/剩余最多 20 条。
func SummarizePlan(dataset *quant.Dataset, plan quant.Result) map[string]any {
	const productionLimit = 40
	targets := make([]map[string]any, 0, len(plan.Targets))
	for _, target := range plan.Targets {
		entry := map[string]any{
			"itemId": target.ItemID, "item": itemName(dataset, target.ItemID),
			"ratePerMinute": target.RatePerMinute,
		}
		if target.Exact != nil && strings.TrimSpace(target.Exact.Decimal) != "" {
			entry["exactDecimal"] = target.Exact.Decimal
		}
		targets = append(targets, entry)
	}
	productions, cut := agentToolkit.ClipSlice(plan.Productions, productionLimit, func(production quant.Production) map[string]any {
		recipeName := ""
		if recipeIndex, ok := dataset.RecipeByID[production.RecipeID]; ok && recipeIndex >= 0 && recipeIndex < len(dataset.Recipes) {
			recipeName = dataset.Recipes[recipeIndex].Name
		}
		return map[string]any{
			"recipeId": production.RecipeID, "recipeName": recipeName,
			"mainItemId": production.MainItemID, "mainItem": itemName(dataset, production.MainItemID),
			"machineCount": production.MachineCount, "outputPerMinute": production.OutputCount,
			"machineId": production.MachineID, "machine": itemName(dataset, production.MachineID),
			"productionMode": production.ProductionMode, "increasePoints": production.IncreasePoints,
		}
	})
	warnings, _ := agentToolkit.ClipSlice(plan.Warnings, 20, func(warning string) string { return agentToolkit.Shorten(warning, 200) })
	return map[string]any{
		"planId": plan.PlanID, "targets": targets,
		"machineCount": plan.MachineCount, "powerMw": plan.PowerMW,
		"productions": productions, "productionsTotal": len(plan.Productions),
		"truncated":     cut || len(plan.RawInputs) > 20 || len(plan.Leftovers) > 20,
		"rawInputs":     summarizeItemRates(dataset, plan.RawInputs, 20),
		"leftovers":     summarizeItemRates(dataset, plan.Leftovers, 20),
		"warnings":      warnings,
		"suggestedName": AutoName(dataset, plan),
	}
}

// summarizeItemRates 职责：转换物品速率摘要列表。
// 使用：计划原料与剩余副产物摘要；边界：最多 limit 条。
func summarizeItemRates(dataset *quant.Dataset, rates []quant.ItemRate, limit int) []map[string]any {
	items, _ := agentToolkit.ClipSlice(rates, limit, func(rate quant.ItemRate) map[string]any {
		return map[string]any{"itemId": rate.ItemID, "item": itemName(dataset, rate.ItemID), "ratePerMinute": rate.RatePerMinute}
	})
	return items
}
