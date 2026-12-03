package industryworkspace

import (
	"testing"

	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/saveanalysis"
)

func TestFactoryPowerReviewCacheScope(t *testing.T) {
	selection := Selection{SnapshotID: "frozen", Tick: 12}
	input := planet.ProductionRequest{Resources: saveanalysis.PlanetResourceDetail{SHA256: "frozen", Tick: 12}}
	input.Plan.PlanetID = 1
	input.Plan.CanRelocate = true
	input.Plan.DeferFactoryFallback = true
	primary, ok := siteConstructionKey(selection, input)
	if !ok {
		t.Fatal("初筛合同未生成缓存键")
	}
	input.Plan.DeferFactoryFallback = false
	complete, ok := siteConstructionKey(selection, input)
	if !ok || complete == primary {
		t.Fatal("补电的强制完整核验沿用了初筛缓存键")
	}
	input.Plan.RetryFactoryTemplates = true
	restored, ok := siteConstructionKey(selection, input)
	if !ok || restored == complete || restored == primary {
		t.Fatal("原模板恢复与未禁用快路的缓存键混用")
	}
}
