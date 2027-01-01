package industryplan

import (
	"context"
	"reflect"
	"slices"
	"strings"
)

// repairEnergyAttempts 保留同一倍率内最近明确失败的完整修复输入。没有改变的资源状态和分工才可跳过废弃试算。
type repairEnergyAttempts struct {
	resolved int
	failed   []assignment
}

// run 只用于失败结果直接废弃的局部修复。未知资源、预算不足和临时量化异常不作为重复失败。
func (a *repairEnergyAttempts) run(ctx context.Context, planets map[int64]Planet, p assignment, evaluate func() Result) (Result, bool) {
	before := knownResourceChecks(planets)
	if before != a.resolved {
		a.resolved, a.failed = before, nil
	}
	for _, old := range a.failed {
		if reflect.DeepEqual(old, p) {
			return Result{}, false
		}
	}
	r := evaluate()
	// 已调查的星球不会在同一轮回退为未知；新调查可能改变同一个分工的结果。
	if ctx.Err() == nil && knownResourceChecks(planets) == before && settledRepairRejection(r) {
		const keep = 24
		if len(a.failed) == keep {
			copy(a.failed, a.failed[1:])
			a.failed = a.failed[:keep-1]
		}
		a.failed = append(a.failed, p)
	}
	return r, true
}

func knownResourceChecks(planets map[int64]Planet) int {
	count := 0
	for _, p := range planets {
		if p.ResourcesKnown || p.resourcesChecked {
			count++
		}
	}
	return count
}

// settledRepairRejection 只记资源、足量燃料和固定电源格网算术明确不足的结果。
func settledRepairRejection(r Result) bool {
	if r.Status != "infeasible" || r.LimitStage != "" ||
		slices.ContainsFunc(r.Warnings, func(w string) bool {
			return strings.Contains(w, "Q_E_") || strings.Contains(w, "context ") || strings.Contains(w, "超时")
		}) {
		return false
	}
	return slices.ContainsFunc(r.External, func(e External) bool { return e.Kind == "resource-shortfall" }) ||
		slices.ContainsFunc(r.Warnings, func(w string) bool {
			return strings.Contains(w, autoPowerUnavailable) || strings.Contains(w, "固定选址格网最多允许") || strings.Contains(w, "允许的电源缺少燃料或戴森球供给")
		})
}
