package industryworkspace

// 文件职责：核对固定域剪枝读取本档全部工地，并透传取消。使用：生成入口边界回归。
// 边界：逐星塔位实际产能由 planet 的真实存档对照覆盖。

import (
	"context"
	"errors"
	"testing"

	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/saveanalysis"
)

// TestFixedMiningCapacityCompleteDomain 区分整域已知零储量、一颗未知及读档取消。
func TestFixedMiningCapacityCompleteDomain(t *testing.T) {
	sites := []industryplan.Planet{{ID: 1}, {ID: 2}, {ID: 3}}
	settings := industryplan.MiningSettings{FacilityID: 2316, SpeedMultiplier: 1.5, FacilityMultiplier: 1}
	for _, source := range []string{"generated", "unknown"} {
		load := func(ctx context.Context, plan industryplan.PlanetPlan) (planet.ProductionRequest, error) {
			d := saveanalysis.PlanetResourceDetail{SHA256: "同档", VeinSource: "saved", Planet: saveanalysis.PlanetResourceSummary{PlanetID: plan.PlanetID}}
			if plan.PlanetID == 3 {
				d.VeinSource = source
			}
			return planet.ProductionRequest{Plan: plan, Resources: d, Options: planet.ProductionOptions{Foundation: "none", Setting: build.Setting{BeltLv: 1}}}, ctx.Err()
		}
		rates, err := fixedMiningCapacity(t.Context(), sites, 1006, settings, "同档", 2, load)
		if (len(rates) == len(sites)) != (source == "generated") || rates[3] != 0 || err != nil {
			t.Fatalf("第三星来源 %s: rates=%v err=%v", source, rates, err)
		}
		if rates, err := fixedMiningCapacity(t.Context(), sites, 1006, settings, "另一存档", 1, load); rates != nil || err != nil {
			t.Fatalf("混入其它存档后被计入，rates=%v err=%v", rates, err)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if rates, err := fixedMiningCapacity(ctx, sites, 1006, settings, "同档", 1, load); rates != nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("中断后仍然计算，rates=%v err=%v", rates, err)
		}
	}
}
