package industryworkspace

// 文件职责：按选档时的真实施工条件汇总获选星域的矿口上界。使用：充分开发试排。
// 边界：仅在整个固定域均获证时返回逐星限额，未勘明星球不能按零供给计入。

import (
	"context"
	"sync"
	"time"

	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/industryplan"
)

// fixedMiningCapacity 逐星使用与正式施工相同的详情及选项。工位数沿用本单配置；单星几何超时可退地质宽界。
func fixedMiningCapacity(ctx context.Context, sites []industryplan.Planet, item int, mining industryplan.MiningSettings, snapshotID string, workers int, load func(context.Context, industryplan.PlanetPlan) (planet.ProductionRequest, error)) (map[int64]float64, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(sites) == 0 || snapshotID == "" {
		return nil, nil
	}
	workers = min(len(sites), max(1, workers))
	bounds := make([]planet.MiningUpper, len(sites))
	workerErrors := make([]error, workers)
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := w; i < len(sites); i += workers {
				input, err := load(ctx, industryplan.PlanetPlan{PlanetID: sites[i].ID})
				if err != nil {
					workerErrors[w] = err
					return
				}
				if input.Resources.SHA256 != snapshotID || input.Resources.Planet.PlanetID != sites[i].ID {
					return
				}
				bounds[i], err = planet.SolidMiningUpper(ctx, input.Resources, input.Options, item, mining, 10*time.Second)
				if err != nil || !bounds[i].Known {
					workerErrors[w] = err
					return
				}
			}
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for _, err := range workerErrors {
		if err != nil {
			return nil, err
		}
	}
	rates := make(map[int64]float64, len(sites))
	for i, bound := range bounds {
		if !bound.Known {
			return nil, nil
		}
		rates[sites[i].ID] = bound.RatePerMinute
	}
	return rates, nil
}
