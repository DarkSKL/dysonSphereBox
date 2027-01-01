package industryplan

// 文件职责：把同一订单已通过的紧凑试排保存为热启动提示。
// 使用：会话方在同档同有效请求命中时供 Plan 先试。边界：不保存蓝图、报告、量化结果或矿区几何。

import (
	"context"
	"maps"
	"slices"

	"DysonSphereBox/helper/quant"
)

// DevelopmentWarmHint 仅保存成功候选的重算顺序与原核验反馈，不是施工回执。
type DevelopmentWarmHint struct {
	process                                   string
	planetIDs                                 []int64
	center                                    int64
	strategy                                  int
	dryFactoryHosts                           []int64
	moves                                     map[string]int64
	previousBlocks                            map[int64][]string
	limits                                    map[resourceSite]float64
	power                                     map[int64]float64
	generators                                map[int64]PowerSource
	powerLimits                               map[resourceSite]int
	preferredAutoPower                        map[int64]int
	fullSearch                                map[int64]factorySearchDepth
	initialFuel                               []quant.ItemRate
	prioritySolid, localSurplusItem           int
	verifyFirst                               int64
	earlyEstimate, exportRelay, fullPlacement bool
}

type developmentWarmKey struct{}
type developmentWarmExchange struct{ previous, next *DevelopmentWarmHint }

// WithDevelopmentWarmHint 注入上次已验证的排布提示并返回本次成功后可提交的提示读取器。
func WithDevelopmentWarmHint(ctx context.Context, previous *DevelopmentWarmHint) (context.Context, func() *DevelopmentWarmHint) {
	x := &developmentWarmExchange{previous: previous}
	return context.WithValue(ctx, developmentWarmKey{}, x), func() *DevelopmentWarmHint { return x.next }
}

func compactWarmState(ctx context.Context) *developmentWarmExchange {
	x, _ := ctx.Value(developmentWarmKey{}).(*developmentWarmExchange)
	return x
}

// rememberCompactDevelopment 只保存重新核验通过的缩域，不复制 Result 中的大对象。
func rememberCompactDevelopment(ctx context.Context, trial developmentRecipeTrial, next Result, fullPlacement bool) {
	x := compactWarmState(ctx)
	policy := next.expansionSeed
	if x == nil || policy == nil || !next.Verified || ctx.Err() != nil {
		return
	}
	x.next = &DevelopmentWarmHint{
		process: trial.Process, planetIDs: worksiteIDs(next), center: next.CenterPlanetID,
		strategy: policy.strategy, dryFactoryHosts: slices.Clone(policy.dryFactoryHosts),
		moves: maps.Clone(policy.moves), limits: maps.Clone(policy.sourceLimits),
		previousBlocks: cloneWarmBlocks(policy.previousBlocks),
		power:          maps.Clone(policy.powerMultipliers), generators: maps.Clone(policy.checkedGenerators),
		powerLimits: maps.Clone(policy.powerSiteLimits), preferredAutoPower: maps.Clone(policy.preferredAutoPower),
		fullSearch: maps.Clone(policy.fullSearch), initialFuel: slices.Clone(next.EnergyNeeds),
		prioritySolid: policy.prioritySolid, localSurplusItem: policy.localSurplusItem, verifyFirst: policy.verifyFirst,
		earlyEstimate: policy.estimateLocalPower, exportRelay: policy.estimateExportRelay, fullPlacement: fullPlacement,
	}
}

func cloneWarmBlocks(before map[int64][]string) map[int64][]string {
	after := maps.Clone(before)
	for id, ids := range after {
		after[id] = slices.Clone(ids)
	}
	return after
}

// replanWarmCompact 在新的普通基准内重建同工艺与同已验获选域，校验全部现合同后方可采用。
func (h *DevelopmentWarmHint) candidate(req Request, prior Result, trials []developmentRecipeTrial) (developmentRecipeTrial, bool) {
	if h == nil || prior.CenterPlanetID != h.center || len(h.planetIDs) == 0 || len(h.planetIDs) >= len(prior.Planets) {
		return developmentRecipeTrial{}, false
	}
	baseline := worksiteIDs(prior)
	for _, id := range h.planetIDs {
		if _, ok := slices.BinarySearch(baseline, id); !ok {
			return developmentRecipeTrial{}, false
		}
	}
	protected := consolidationProtectedSites(req, prior)
	var drops []int64
	for _, id := range baseline {
		if _, kept := slices.BinarySearch(h.planetIDs, id); !kept {
			if protected[id] {
				return developmentRecipeTrial{}, false
			}
			drops = append(drops, id)
		}
	}
	for _, trial := range trials {
		if trial.Process != h.process {
			continue
		}
		trial.Drops = drops
		policy := &trial.Policy
		policy.strategy, policy.moves = h.strategy, maps.Clone(h.moves)
		policy.previousBlocks = cloneWarmBlocks(h.previousBlocks)
		policy.verifyFirst, policy.prioritySolid, policy.localSurplusItem = h.verifyFirst, h.prioritySolid, h.localSurplusItem
		policy.dryFactoryHosts = slices.DeleteFunc(slices.Clone(h.dryFactoryHosts), func(id int64) bool {
			_, kept := slices.BinarySearch(h.planetIDs, id)
			return !kept
		})
		for block, id := range policy.moves {
			if _, kept := slices.BinarySearch(h.planetIDs, id); !kept {
				delete(policy.moves, block)
			}
		}
		policy.sourceLimits, policy.powerMultipliers = maps.Clone(h.limits), maps.Clone(h.power)
		policy.checkedGenerators, policy.fullSearch = maps.Clone(h.generators), maps.Clone(h.fullSearch)
		policy.powerSiteLimits, policy.preferredAutoPower = maps.Clone(h.powerLimits), maps.Clone(h.preferredAutoPower)
		policy.initialFuel = slices.Clone(h.initialFuel)
		policy.estimateLocalPower, policy.estimateExportRelay = h.earlyEstimate, h.exportRelay
		return trial, true
	}
	return developmentRecipeTrial{}, false
}
