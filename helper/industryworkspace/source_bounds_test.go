package industryworkspace

// 文件职责：验证来源预检的失败证据匹配有序施工前缀。
// 使用：切换需量、出带或前后序矿种；边界：真实短带回退另由 planet 测试覆盖。

import (
	"testing"

	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/saveanalysis"
)

// TestSourceFailureCacheRequiresMiningPrefix 保证窄化命中只放宽终点需求和未执行的后缀。
func TestSourceFailureCacheRequiresMiningPrefix(t *testing.T) {
	dry, waterHeight := int64(0), 0.0
	plan := industryplan.PlanetPlan{PlanetID: 105, Mines: []industryplan.Mine{
		{ItemID: 1001, FacilityID: 2301},
		{ItemID: 1006, FacilityID: 2301, RatePerMinute: 150},
		{ItemID: 1004, FacilityID: 2301, RatePerMinute: 300},
	}}
	detail := saveanalysis.PlanetResourceDetail{
		Planet:  saveanalysis.PlanetResourceSummary{PlanetID: plan.PlanetID},
		Terrain: saveanalysis.PlanetTerrain{WaterItemID: &dry, WaterHeight: &waterHeight},
	}
	_, err := planet.SurveySourceLoad(t.Context(), planet.ProductionRequest{Plan: plan, Resources: detail})
	receipt := planet.MiningFailureRangeFromError(err)
	if receipt == nil || receipt.MineIndex() != 1 {
		t.Fatalf("应返回第二项固矿失败回执，实际 %v", err)
	}
	var cache sourceFailureCache
	mines := sourceMiningSites(plan, sourceExportItems(plan))
	cache.remember(plan.PlanetID, mines, receipt)
	mines[1].Rate = 220
	mines[2].Facility = 2316
	found := cache.lookup(plan.PlanetID, mines)
	if found == nil || found.Item != 1006 || found.AvailableRatePerMinute != 0 ||
		found.Message != "可避让并接驳的采集点不足，已接驳 0 个矿点，尚缺 220.000 件/分钟" {
		t.Fatalf("变更末项速率或失败之后的合同应可复用，实际 %v", found)
	}
	if cache.lookup(106, mines) != nil {
		t.Fatal("不能跨星复用")
	}
	mines[0].Rate = 1
	if cache.lookup(plan.PlanetID, mines) != nil {
		t.Fatal("前序速率变动后必须重跑")
	}
	mines[0].Rate, mines[1].Export = 0, true
	if cache.lookup(plan.PlanetID, mines) != nil {
		t.Fatal("失败矿的出带模式变化后必须重跑")
	}
}
