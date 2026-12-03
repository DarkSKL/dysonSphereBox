package industryplan

// 文件职责：证明零光子外供时某些正产量目标不可达；使用：分工前；边界：证明失败时保留原完整求解。

import (
	"math"
	"slices"

	"DysonSphereBox/helper/quant"
)

// provenZeroPhotonDeficit 只在已量化方案存在正光子需求且玩家明确封顶为零时，尝试排除所有替代配方及联产。
func provenZeroPhotonDeficit(req Request, base quant.Result) bool {
	limit := req.Dyson.ExternalPhotonLimitPerMinute
	if req.Dyson.Mode != "external" || limit == nil || *limit != 0 ||
		!slices.ContainsFunc(base.RawInputs, func(input quant.ItemRate) bool {
			return input.ItemID == criticalPhotonID && input.RatePerMinute > 0
		}) {
		return false
	}
	dataset, err := quant.LoadDataset(req.Quant.Dataset)
	if err != nil {
		return false
	}
	return photonTargetFloor(req.Quant, dataset) > 0
}

// closedZeroPhotonRejection 仅接受 settleEnergy 已计完配方、燃料与发电的原版账目。
func closedZeroPhotonRejection(item Result) bool {
	supply := item.ExternalPhotonSupply
	return item.Status == "infeasible" && len(item.Planets) != 0 && supply != nil &&
		supply.LimitPerMinute != nil && *supply.LimitPerMinute == 0 &&
		finite(supply.RequiredPerMinute) && supply.RequiredPerMinute > 0 &&
		supply.ShortfallPerMinute == supply.RequiredPerMinute
}

// photonTargetFloor 职责：由全部潜在生产路线向目标传播毛产出下界；使用：零光子预检。
// 边界：未证明的环、已有产线和外供路径保持可用；任一目标的证明可用，多个目标的下界不相加。
func photonTargetFloor(req quant.Request, dataset *quant.Dataset) float64 {
	photon, found := dataset.ByID[criticalPhotonID]
	if !found || !dataset.ExternalOnly[photon.Name] || len(dataset.Choices[photon.Name]) != 0 || len(req.Settings.NaturalProductionLine) != 0 {
		return 0
	}
	// 现有计量引擎的额外产出来自增产和特殊加速模式，二者的基础倍率不超过 2。
	outputScale := 2 * max(1, req.Settings.IncRate, req.Settings.AccRate)
	if !finite(outputScale) {
		return 0
	}
	cost := map[int]float64{criticalPhotonID: 1}
	for {
		changed := false
		for _, item := range dataset.Items {
			if cost[item.ID] != 0 || dataset.ExternalOnly[item.Name] || req.Settings.MineralizeList[item.Name] ||
				slices.Contains(req.Settings.DirectResourceItemIDs, item.ID) {
				continue
			}
			if bound := photonProductFloor(dataset, item, cost, outputScale); bound > 0 {
				cost[item.ID] = bound
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	best := 0.
	for _, target := range req.Targets {
		// 留一半数值余量，再避开量化对微小差额的容差。该界只作是否继续搜索的证据。
		bound := target.RatePerMinute * cost[target.ItemID] / 2
		if finite(bound) && bound > quant.FlowTolerance(0, target.RatePerMinute) {
			best = max(best, bound)
		}
	}
	return best
}

// photonProductFloor 职责：计算一件产物的保守光子成本；使用：已经证明过的原料。
// 边界：一个可作外供或不依赖已证原料的路线会阻断证明；不同配方的产出上界允许重复使用同一份光子。
func photonProductFloor(dataset *quant.Dataset, item quant.Item, cost map[int]float64, outputScale float64) float64 {
	choices := dataset.Choices[item.Name]
	if len(choices) == 0 {
		return 0
	}
	floor := math.Inf(1)
	for _, index := range choices {
		r := dataset.Recipes[index]
		if len(r.Factories) == 0 || slices.ContainsFunc(r.Factories, func(id int) bool {
			kind, _ := quant.MachineKind(id)
			return kind < 0
		}) {
			// 非施工设施的产物在量化中可能成为外供。
			return 0
		}
		output := 0.
		for i, id := range r.Results {
			if id == item.ID {
				output += r.ResultCounts[i]
			}
		}
		spent := 0.
		for i, id := range r.Items {
			spent = max(spent, cost[id]*r.ItemCounts[i])
		}
		bound := spent / (output * outputScale)
		if !finite(bound) || bound <= 0 {
			return 0
		}
		floor = min(floor, bound)
	}
	// 合并多个生产路线时，不能假设不同上游产物需要各自消耗一份相同的光子。
	return floor / float64(len(choices))
}
