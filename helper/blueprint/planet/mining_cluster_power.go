package planet

// 职责：实装缺电时复用同一批已落位的制造、收发与采集；使用：全量扩采已完成后。
// 边界：只保留完整通过末段复核的布局。没有已验前缀时，其他故障仍交给原搜索。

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
	return verifiedMiningPrefix(ctx, len(mining)-baseMines, finish)
}

// verifiedMiningPrefix 在全量欠电后缩短可选扩采序列。更长前缀的退件不应丢掉已通过施工核验的短前缀。
func verifiedMiningPrefix(ctx context.Context, total int, finish func(int) (ProductionResult, error)) (ProductionResult, error) {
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
		if low == 0 && !errors.As(err, &power) {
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
	best.Actual.Warnings = append(best.Actual.Warnings, optionalMiningLimitNotice(low, limitCause))
	return best, nil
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
			return "已核验本单施工。同矿堆扩采未通过供电核验，已保留原有矿机布局。"
		}
		return fmt.Sprintf("已在产线使用的矿堆增设 %d 台固体矿机。更多矿机未通过供电核验，未纳入施工清单。", extra)
	}
	if extra == 0 {
		return fmt.Sprintf("已保留原有矿机布局。同矿堆扩采受限：%v", limit)
	}
	return fmt.Sprintf("已在产线使用的矿堆增设 %d 台固体矿机。继续扩采时遇到限制：%v", extra, limit)
}
