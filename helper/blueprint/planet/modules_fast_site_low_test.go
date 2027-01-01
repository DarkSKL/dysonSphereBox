package planet

// 文件职责：复核低算力多组合工地的快速搜索范围；使用：单槽候选回归；边界：不启动重型工位或跨星规划。
import (
	"testing"

	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/saveanalysis"
)

// TestLowFastSiteKeepsOriginalFallback 职责：限定低档首轮中超过单个直连组的快试；使用：单槽分工回归；边界：限额、缺电及原档复核不进快试。
func TestLowFastSiteKeepsOriginalFallback(t *testing.T) {
	trial := &moduleSubdivision{}
	input := ProductionRequest{
		Plan:    industryplan.PlanetPlan{CanRelocate: true, DeferFactoryFallback: true, Plan: quant.Result{MachineCount: directModuleMachines + 1}},
		Options: ProductionOptions{Profile: "low", subdivision: trial},
	}
	if !fastSiteFirstPass(input, nil, 1, 0, false) || pairFirstSitePass(input, 1, false) {
		t.Fatal("可恢复的多组合低档应进入既有单槽快试，不能启用标准档的组序调整")
	}
	if fastSiteFirstPass(input, nil, 1, 1, false) || fastSiteFirstPass(input, nil, 1, 0, true) || fastSiteFirstPass(input, nil, 0, 0, false) {
		t.Fatal("快试不能越过功率、预算或候选槽位边界")
	}
	req := Request{PlanetID: 101}
	input.Resources.SHA256 = "snapshot"
	fast := manufacturingPlacementInput(t.Context(), &req, input, nil, 1, 1, 2, false)
	trial.retryFastSite = true
	baseline := manufacturingPlacementInput(t.Context(), &req, input, nil, 1, 1, 2, false)
	if fastSiteFirstPass(input, nil, 1, 0, false) || fast == baseline {
		t.Fatal("同合同完整重试仍走快试或读取其整星装配")
	}
	trial.retryFastSite = false
	input.Plan.Plan.MachineCount--
	if fastSiteFirstPass(input, nil, 1, 0, false) {
		t.Fatal("没有三行直连的小工地不应进入快试")
	}
	input.Plan.Plan.MachineCount++
	input.Plan.DeferFactoryFallback = false
	if fastSiteFirstPass(input, nil, 1, 0, false) {
		t.Fatal("没有完整分工后备的常规低档工地不应进入快试")
	}
	input.Plan.DeferFactoryFallback = true
	input.Plan.CanRelocate = false
	if fastSiteFirstPass(input, nil, 1, 0, false) {
		t.Fatal("原工地完整复核不应启用低档快试")
	}
}

// TestLowSmallConnectedFastSite 区分二行与三行直连，并确认同星完整复核仍使用原键。
// 职责：锁定小工地首轮快试范围；使用：单槽回归；边界：不改变标准槽或原搜索档。
func TestLowSmallConnectedFastSite(t *testing.T) {
	trial := &moduleSubdivision{}
	input := ProductionRequest{
		Plan:      industryplan.PlanetPlan{CanRelocate: true, DeferFactoryFallback: true, Plan: quant.Result{MachineCount: 96}},
		Options:   ProductionOptions{Profile: "low", subdivision: trial},
		Resources: saveanalysis.PlanetResourceDetail{SHA256: "snapshot"},
	}
	two := directModules{{1: 1}, {0: 1}, nil}
	three := directModules{{1: 1, 2: 1}, {0: 1}, {0: 1}}
	if fastSiteFirstPass(input, two, 1, 0, false) || !fastSiteFirstPass(input, three, 1, 0, false) || fastSiteFirstPass(input, three, 2, 0, false) {
		t.Fatal("仅有三行直连的单槽小工地才应进入额外快试")
	}
	req := Request{PlanetID: 101}
	fast := manufacturingPlacementInput(t.Context(), &req, input, three, 1, 1, 2, false)
	trial.retryFastSite = true
	full := manufacturingPlacementInput(t.Context(), &req, input, three, 1, 1, 2, false)
	if fast == full || fastSiteFirstPass(input, three, 1, 0, false) {
		t.Fatal("小工地完整重试仍走快试或读取快试装配")
	}
	trial.retryFastSite = false
	input.Plan.DeferFactoryFallback = false
	if fastSiteFirstPass(input, three, 1, 0, false) {
		t.Fatal("无完整后备的三行直连不应进入快试")
	}
}
