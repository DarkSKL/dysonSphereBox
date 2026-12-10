package planet

// 文件职责：复核低算力大型工地的快速搜索范围；使用：单槽候选回归；边界：不启动重型工位或跨星规划。
import (
	"testing"

	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
)

// TestLowLargeFastSiteKeepsOriginalFallback 职责：限定低档首轮的大工地快试；使用：单槽分工回归；边界：小工地、限额、缺电及原档复核不进快试。
func TestLowLargeFastSiteKeepsOriginalFallback(t *testing.T) {
	trial := &moduleSubdivision{}
	input := ProductionRequest{
		Plan:    industryplan.PlanetPlan{CanRelocate: true, DeferFactoryFallback: true, Plan: quant.Result{MachineCount: fastSiteMinMachines}},
		Options: ProductionOptions{Profile: "low", subdivision: trial},
	}
	if !fastSiteFirstPass(input, 1, 0, false) || pairFirstSitePass(input, 1, false) {
		t.Fatal("大型低档应进入既有单槽快试，不能启用标准档的组序调整")
	}
	if fastSiteFirstPass(input, 1, 1, false) || fastSiteFirstPass(input, 1, 0, true) || fastSiteFirstPass(input, 0, 0, false) {
		t.Fatal("快试不能越过功率、预算或候选槽位边界")
	}
	req := Request{PlanetID: 101}
	input.Resources.SHA256 = "snapshot"
	fast := manufacturingPlacementInput(t.Context(), &req, input, nil, 1, 1, 2, false)
	trial.retryFastSite = true
	baseline := manufacturingPlacementInput(t.Context(), &req, input, nil, 1, 1, 2, false)
	if fastSiteFirstPass(input, 1, 0, false) || fast == baseline {
		t.Fatal("同合同完整重试仍走快试或读取其整星装配")
	}
	trial.retryFastSite = false
	input.Plan.Plan.MachineCount--
	if fastSiteFirstPass(input, 1, 0, false) || !fastSiteFirstPass(input, 2, 0, false) {
		t.Fatal("低档没有按大型阈值收窄，或原标准档改变")
	}
	input.Plan.Plan.MachineCount++
	input.Plan.CanRelocate = false
	if fastSiteFirstPass(input, 1, 0, false) {
		t.Fatal("原工地完整复核不应启用低档快试")
	}
}
