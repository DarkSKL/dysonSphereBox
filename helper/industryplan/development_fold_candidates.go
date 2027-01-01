package industryplan

// 文件职责：在原工包的全部可撤工地中比较实物重建量，选出可一起交给施工核验的搬迁。
// 使用：固定目标的充分开发。边界：报价只决定核验顺序，矿机预检通过仍须核对承接星、旧航路和交付端口。

import (
	"context"
	"math"
	"slices"

	"DysonSphereBox/helper/industryplan/search"
)

type foldHostsKey struct{}

type foldOption struct {
	move developmentFold
	host PlanetPlan
	work int
}

// selectFolds 同时考虑矿场和工厂。多个撤站共用承接星时按累计矿量和电力核对。
func (seed *developmentSeed) selectFolds(ctx context.Context, world World, prior Result, sites []int64, screen developmentScreen) ([]developmentFold, error) {
	pool := newSourceConsolidationPool(seed.request, world, prior)
	protected := consolidationProtectedSites(seed.request, prior)
	var options []foldOption
	for _, drop := range sites {
		if err := search.Checkpoint(ctx); err != nil {
			return nil, err
		}
		for _, host := range seed.rankedHosts(prior, drop, pool, protected) {
			quote, ok := seed.absorbWorksite(ctx, world, prior, drop, host)
			if !ok {
				continue
			}
			option := foldOption{move: developmentFold{drop: drop, host: host}}
			for _, site := range quote.Planets {
				if site.PlanetID == host {
					option.host = site
				}
			}
			if !screen.hostFits(ctx, option.host, pool) {
				continue
			}
			option.work = foldRebuildWork(quote, prior, screen.rows)
			if !screen.localWork(option.work, 1) {
				continue
			}
			options = append(options, option)
		}
	}
	slices.SortStableFunc(options, func(a, b foldOption) int { return a.work - b.work })
	limit := int(math.Ceil(math.Sqrt(float64(len(prior.Planets)))))
	used := map[int64]bool{}
	moves := map[int64]int64{}
	var result []developmentFold
	for _, option := range options {
		if err := search.Checkpoint(ctx); err != nil {
			return nil, err
		}
		drop, host := option.move.drop, option.move.host
		if moves[drop] != 0 || used[drop] || moves[host] != 0 {
			continue
		}
		moves[drop] = host
		receiver := option.host
		if len(moves) > 1 {
			combined, ok := seed.absorbWorksites(ctx, world, prior, moves)
			if !ok || !screen.localWork(foldRebuildWork(combined, prior, screen.rows), len(moves)) {
				delete(moves, drop)
				continue
			}
			i := slices.IndexFunc(combined.Planets, func(p PlanetPlan) bool { return p.PlanetID == host })
			if i < 0 || !screen.hostFits(ctx, combined.Planets[i], pool) {
				delete(moves, drop)
				continue
			}
			receiver = combined.Planets[i]
		}
		// 只预检会实际派发的累计合同，单项旧报价不能替代合并后的矿区。
		if world.CheckSourceSites != nil && world.CheckSourceSites(ctx, receiver) != nil {
			delete(moves, drop)
			continue
		}
		used[host] = true
		result = append(result, option.move)
		if len(result) == limit {
			break
		}
	}
	return result, ctx.Err()
}

// foldRebuildWork 只累计需要重做物理布局的设备。工包依然按实际施工合同验收。
func foldRebuildWork(next, prior Result, rows map[int64]PlanetPlan) int {
	work := 0
	for _, site := range next.Planets {
		old := verifiedLayout{site: rows[site.PlanetID], actual: prior.Actuals[site.PlanetID]}
		_, recorded := prior.Actuals[site.PlanetID]
		if _, reusable := old.actualFor(site); !recorded || !reusable {
			work += layoutWork(site)
		}
	}
	return work
}

// selectFoldSplit 再尝试用多颗已有矿场的实接余量共同撤掉一站，选择与本批合并后重建量最小的报价。
func (seed *developmentSeed) selectFoldSplit(ctx context.Context, world World, prior Result, screen developmentScreen, moves map[int64]int64) developmentSplitTrial {
	var picked developmentSplitTrial
	bestWork := math.MaxInt
	for _, trial := range developmentSplitCandidates(ctx, seed.request, world, prior) {
		if ctx.Err() != nil {
			break
		}
		quote, ok := seed.absorbWorksitesWithSplit(ctx, world, prior, moves, trial)
		if !ok {
			continue
		}
		if work := foldRebuildWork(quote, prior, screen.rows); work < bestWork && screen.localWork(work, len(moves)+1) {
			picked, bestWork = trial, work
		}
	}
	return picked
}
