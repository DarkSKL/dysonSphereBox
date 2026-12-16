package planet

// 职责：实装缺电时复用同一批已落位的制造、收发与采集；使用：全量扩采已完成后。
// 边界：必须完全通过原末段复核，其他故障或必需布局缺电仍交给原搜索。

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
)

// finishClusterPower 以独立副本对同一扩采顺序试排供电；仅实装缺电才缩短可选矿机序列。
func finishClusterPower(ctx context.Context, input ProductionRequest, prefix Request, actual industryplan.PlanetActual, mining []MiningCoverage, baseMines int, catalog *placement.Catalog, stage func(string)) (ProductionResult, error) {
	finish := func(extra int) (ProductionResult, error) {
		end := len(prefix.Objects)
		if baseMines+extra < len(mining) {
			end = mining[baseMines+extra].BuildingIndex
		}
		request := prefix
		request.Objects = slices.Clone(prefix.Objects[:end])
		for i := range request.Objects {
			request.Objects[i].Building.Parameters = slices.Clone(request.Objects[i].Building.Parameters)
		}
		request.Protected = slices.Clone(prefix.Protected)
		request.localPorts = slices.Clone(prefix.localPorts)
		request.exportFeeds = maps.Clone(prefix.exportFeeds)
		request.droneChargingMW = maps.Clone(prefix.droneChargingMW)
		request.mineCoverage = mining[:baseMines+extra]
		result := actual
		result.Ports = slices.Clone(actual.Ports)
		result.Fleet = slices.Clone(actual.Fleet)
		result.Warnings = slices.Clone(actual.Warnings)
		return finishProduction(ctx, input, request, result, request.mineCoverage, extra, catalog, stage)
	}
	total := len(mining) - baseMines
	result, originalErr := finish(total)
	var power *industryplan.PowerLoadError
	if originalErr == nil || ctx.Err() != nil || !errors.As(originalErr, &power) {
		return result, originalErr
	}

	// 通过的短前缀已经包含全部必需工区。仅在没有可交付的扩采方案时才核验零扩采，
	// 避免为不会采用的基准图复制整星建筑、布电和编码。
	var best ProductionResult
	low, high := 0, total
	limitCause := originalErr
	for high-low > 1 {
		mid := low + (high-low)/2
		next, err := finish(mid)
		if ctx.Err() != nil {
			return ProductionResult{}, ctx.Err()
		}
		if err == nil {
			best, low = next, mid
			continue
		}
		if !errors.As(err, &power) {
			return ProductionResult{}, originalErr
		}
		high, limitCause = mid, err
	}
	if low == 0 {
		var err error
		best, err = finish(0)
		if ctx.Err() != nil {
			return ProductionResult{}, ctx.Err()
		}
		if err != nil {
			return ProductionResult{}, originalErr
		}
	}
	best.Actual.Warnings = append(best.Actual.Warnings, input.miningLimitNotice(low, limitCause))
	return best, nil
}

// miningLimitNotice 全星开发还可能接入油井与液泵，按实装采集设施计数。
func (input ProductionRequest) miningLimitNotice(extra int, limit error) string {
	if input.Options.DevelopResources != nil {
		return fmt.Sprintf("本星另接入 %d 台采集设施。其余矿路未通过供电、物流或施工核验，未纳入施工清单。", extra)
	}
	return optionalMiningLimitNotice(extra, limit)
}

// optionalMiningLimitNotice 只描述已验工区以外的扩采限制，不把被淘汰候选的供电故障归到成品。
func optionalMiningLimitNotice(extra int, limit error) string {
	var power *industryplan.PowerLoadError
	var placement *Error
	var geometry *blueprint.Error
	if errors.As(limit, &power) || errors.As(limit, &placement) && (placement.Code == "PLANET_POWER" ||
		placement.Code == "PLANET_POWER_SITE" || placement.Code == "PLANET_POWER_GRID") ||
		errors.As(limit, &geometry) && (geometry.Code == "GEN_E_POWER_COVERAGE" || geometry.Code == "GEN_E_POWER_NETWORK") {
		if extra == 0 {
			return "已核验本单施工。额外矿机未通过供电核验，未纳入施工清单。"
		}
		return fmt.Sprintf("已核验新建工区，另接入 %d 台固体矿机。更多矿机未通过供电核验，未纳入施工清单。", extra)
	}
	return fmt.Sprintf("已在原订单之外接入 %d 台固体矿机。继续扩采时遇到限制：%v", extra, limit)
}
