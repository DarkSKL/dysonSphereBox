package industryplan

// 文件职责：在固定目标下选择互不冲突的撤站与承接星，批量验证合并后的完整工包。
// 使用：充分开发先复用普通分工的运输及燃料合同。边界：矿源预检只用于选址，不能代替整星核验。

import (
	"context"
	"maps"
	"slices"

	"DysonSphereBox/helper/industryplan/search"
	"DysonSphereBox/helper/quant"
)

// developmentFold 表示一次定向的整站合并，源站和承接站均来自同一已验工包。
type developmentFold struct{ drop, host int64 }

// reviewLocalFolds 将轻量候选匹配给已有工地，再把共享航线和供电条件一次结算。
// 单批落位失败时缩小范围，继续保留原合同。工地数为零或一的订单无须做这轮搜索。
func (seed *developmentSeed) reviewLocalFolds(ctx context.Context, world World, prior Result, sites []int64, validate Validator, progress func(Progress), start func(int64), accept func(Result, int64, ...DevelopmentRelocation) bool) error {
	if len(sites) == 0 {
		return nil
	}
	screen := newDevelopmentScreen(prior)
	rows := screen.rows
	folds, err := seed.selectFolds(ctx, world, prior, sites, screen)
	if err != nil {
		return err
	}
	moves := make(map[int64]int64, len(folds))
	for _, fold := range folds {
		moves[fold.drop] = fold.host
	}
	split := seed.selectFoldSplit(ctx, world, prior, screen, moves)
	for len(folds) > 0 || split.Drop != 0 {
		if err := search.Checkpoint(ctx); err != nil {
			return err
		}
		lead := split.Drop
		if len(folds) > 0 {
			lead = folds[0].drop
		}
		start(lead)
		var next Result
		var ok bool
		if split.Drop != 0 {
			next, ok = seed.absorbWorksitesWithSplit(ctx, world, prior, moves, split)
		} else {
			next, ok = seed.absorbWorksites(ctx, world, prior, moves)
		}
		var failedHost int64
		if ok {
			policy := expansionAssignment(prior, seed.base)
			for _, fold := range folds {
				donor := rows[fold.drop]
				for i, block := range donor.BlockIDs {
					row := donor.Plan.Productions[i]
					policy.moves[block] = fold.host
					progress(Progress{Phase: "consolidate", PlanetID: fold.drop,
						Trace: &ProgressTrace{Kind: "factory-move-trial", ToPlanetID: fold.host, ItemID: row.MainItemID, MachineCount: row.MachineCount}})
				}
			}
			hosts := make(map[int64]bool, len(folds))
			for _, fold := range folds {
				hosts[fold.host] = true
			}
			if split.Drop != 0 {
				hosts[split.Host] = true
				for _, route := range split.Routes {
					hosts[route.FromPlanetID] = true
				}
			}
			trialCtx := context.WithValue(ctx, foldHostsKey{}, hosts)
			// 承接矿量时沿用未换工序的初排提示，实物回执仍按新合同生成。
			// 换厂或原模板放不下时保留完整搜索。
			bad, err := verifyCandidate(trialCtx, &next, prior, policy, world, retryUnchangedFactories(validate, rows), progress)
			if err == nil {
				next.Verified, next.expansionSeed = true, &policy
				finalizeVerifiedFleet(&next)
			} else {
				failedHost = bad
				progress(Progress{Phase: "consolidate", PlanetID: bad, RepairReason: err.Error(), Trace: repairTrace(err)})
			}
		}
		var changes []DevelopmentRelocation
		if next.Verified {
			for _, fold := range folds {
				donor := rows[fold.drop]
				change := DevelopmentRelocation{FromPlanetID: fold.drop, ToPlanetID: fold.host, Machines: donor.Plan.MachineCount}
				for _, mine := range donor.Mines {
					change.Mines = append(change.Mines, quant.ItemRate{ItemID: mine.ItemID, RatePerMinute: mine.RatePerMinute})
				}
				changes = append(changes, change)
			}
			changes = append(changes, split.relocations()...)
		}
		if accept(next, lead, changes...) {
			return nil
		}
		failedFold := slices.ContainsFunc(folds, func(f developmentFold) bool { return f.host == failedHost })
		if split.Drop != 0 && (!failedFold || failedHost == split.Host || slices.ContainsFunc(split.Routes, func(r Route) bool {
			return r.FromPlanetID == failedHost || r.ToPlanetID == failedHost
		})) {
			split = developmentSplitTrial{}
			continue
		}
		// 只撤回与退件相关的合并，避免移除无关的分流后再次派发相同的失败合同。
		keep := len(folds) / 2
		if failedHost != 0 {
			for i := len(folds) - 1; i >= 0; i-- {
				if folds[i].host == failedHost {
					delete(moves, folds[i].drop)
					folds = slices.Delete(folds, i, i+1)
					keep = len(folds)
					break
				}
			}
		}
		for _, fold := range folds[keep:] {
			delete(moves, fold.drop)
		}
		folds = folds[:keep]
	}
	return ctx.Err()
}

// relocations 将同一撤站分摊给多颗矿场的实际采量归并到各自工地，含原料就地消纳。
func (split developmentSplitTrial) relocations() []DevelopmentRelocation {
	rates := map[int64]map[int]float64{}
	for _, route := range split.Routes {
		if rates[route.FromPlanetID] == nil {
			rates[route.FromPlanetID] = map[int]float64{}
		}
		rates[route.FromPlanetID][route.ItemID] += route.RatePerMinute
	}
	var moves []DevelopmentRelocation
	for _, id := range slices.Sorted(maps.Keys(rates)) {
		change := DevelopmentRelocation{FromPlanetID: split.Drop, ToPlanetID: id}
		for _, item := range slices.Sorted(maps.Keys(rates[id])) {
			change.Mines = append(change.Mines, quant.ItemRate{ItemID: item, RatePerMinute: rates[id][item]})
		}
		moves = append(moves, change)
	}
	return moves
}
