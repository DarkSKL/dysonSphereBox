package industryplan

import (
	"maps"
	"reflect"
)

// queueRetainedFullSearch 合并仍待派的相同完整施工合同，不把一次失败记成可复用结论。
func queueRetainedFullSearch(queue []evaluated, candidate evaluated) []evaluated {
	for _, checked := range queue {
		if reflect.DeepEqual(checked.policy, candidate.policy) && reflect.DeepEqual(checked.result.Planets, candidate.result.Planets) {
			return queue
		}
	}
	return append(queue, candidate)
}

// nextFactorySearch 只根据实际施工返回的未试模板或纬区晋级。施工身份不变，每颗失败星在同一候选内最多检查到全纬区。
func nextFactorySearch(policy assignment, planetID int64, miss *FactoryPlacementError, single bool) (assignment, bool) {
	depth := policy.fullSearch[planetID]
	if planetID == 0 || miss == nil || (!miss.DeferredRegions && !miss.DeferredTemplates) || miss.MinimumPowerMW != 0 || depth >= allFactoryRegions {
		return policy, false
	}
	var next factorySearchDepth
	switch {
	case single:
		next = allFactoryRegions
	case depth == quickFactorySearch && miss.DeferredTemplates:
		next = retryQuickFactorySearch
	case depth < centerFactorySearch:
		next = centerFactorySearch
	default:
		next = allFactoryRegions
	}
	policy.fullSearch = maps.Clone(policy.fullSearch)
	if policy.fullSearch == nil {
		policy.fullSearch = map[int64]factorySearchDepth{}
	}
	policy.fullSearch[planetID] = next
	return policy, true
}
