package agent

import (
	"context"
	"encoding/json"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestBlueprintProductionOptions 验证 MCP 参数经量化后仍保留设备偏好和喷涂，而研究站层数可随方案缓存传递。
func TestBlueprintProductionOptions(t *testing.T) {
	dataset, err := quant.LoadVanillaDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	var input solveProductionArgs
	if err := json.Unmarshal([]byte(`{"smelterLevel":3,"assemblerLevel":4,"labLevel":2,"chemicalLevel":2,"productionMode":1,"increasePoints":2,"maxLays":8}`), &input); err != nil {
		t.Fatal(err)
	}
	request := defaultSolveRequest([]quant.Target{{ItemID: 6001, RatePerMinute: 60}}, dataset)
	if err := applyProductionOptions(&request, dataset, input); err != nil {
		t.Fatal(err)
	}
	if request.Settings.StackResearchLab != 8 {
		t.Fatal("研究站层数未传入量化请求")
	}
	for i, recipe := range dataset.Recipes {
		scheme := request.Scheme.SchemeForRecipe[i]
		levels := map[int]int{1: 2, 2: 1, 4: 3, 15: 1}
		if level, ok := levels[recipe.Type]; ok && len(recipe.Factories) > level && scheme.Building != level {
			t.Fatalf("配方 %d 的建筑档位不正确", recipe.ID)
		}
		if recipe.Proliferator&1 != 0 && (scheme.ProductionMode != 1 || scheme.IncreasePoints != 2) {
			t.Fatalf("配方 %d 的喷涂参数未应用", recipe.ID)
		}
	}
	plan, err := quant.Solve(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	agent := &AgentService{}
	agent.rememberPlan(plan, int(request.Settings.StackResearchLab))
	_, layers, ok := agent.cachedPlan(plan.PlanID)
	if !ok || layers != 8 {
		t.Fatal("量化方案未保存研究站层数")
	}
}

// TestBlueprintGenerationOptions 验证显式关闭供电、物流设施、纬带和旧平面参数的传递及互斥校验。
func TestBlueprintGenerationOptions(t *testing.T) {
	var input startBlueprintGenerationArgs
	if err := json.Unmarshal([]byte(`{"beltLv":3,"inserterLv":4,"needPower":false,"enableFlowMonitor":true,"enableIntermediateBuffer":true,"requestStationWarpers":true,"stationInputPilerLevel":4,"latitudeZone":"ring2-north-center","expandAdjacent":false}`), &input); err != nil {
		t.Fatal(err)
	}
	setting, surface, err := generationOptions(input, 4, "dense", 8)
	if err != nil {
		t.Fatal(err)
	}
	if setting.BeltLv != 3 || setting.InserterLv != 4 || setting.MaxLays != 8 || *setting.NeedPower || !setting.EnableFlowMonitor || !setting.EnableIntermediateBuffer || !setting.RequestStationWarpers || setting.StationInputPilerLevel != 4 || surface.LatitudeZone != "ring2-north-center" || surface.ExpandAdjacent {
		t.Fatalf("布局参数传递不完整：%+v %+v", setting, surface)
	}
	if _, _, err := generationOptions(input, 1, "dense", 8); err == nil {
		t.Fatal("直连模式接受了星际塔选项")
	}
	var planar startBlueprintGenerationArgs
	if err := json.Unmarshal([]byte(`{"surfaceMode":"planar","maxMachineInALine":42,"blockWidthLimit":120,"mergeType":1}`), &planar); err != nil {
		t.Fatal(err)
	}
	setting, surface, err = generationOptions(planar, 1, "standard", 3)
	if err != nil || surface != nil || setting.MaxMachineInALine != 42 || setting.BlockWidthLimit != 120 || setting.MergeType != 1 {
		t.Fatalf("旧平面布局参数不正确：%+v %+v %v", setting, surface, err)
	}
	planar.SurfaceMode = "autoTropic"
	if _, _, err := generationOptions(planar, 1, "standard", 3); err == nil {
		t.Fatal("自动球面接受了旧平面专属参数")
	}
}
