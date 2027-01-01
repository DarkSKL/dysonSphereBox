package industryplan

// 文件职责：利用同批在途工地各自的实际制造反馈。使用：大型分工修复时一起迁移失败后缀。边界：保留单星修复后备，所有新分工仍须重新量化并实摆。

import (
	"errors"
	"maps"
	"slices"
)

// repairMeasuredBatchPower 对同轮实测欠电的全部工地一次补电，保持矿源与制造分工。
// 混合修复若因运输改线而不可用，仍可沿用这部分实测结果，避免每颗星重做一次完整施工。
func repairMeasuredBatchPower(policy assignment, previous Result, firstSite int64, batch *siteFeedbackBatch) (assignment, bool) {
	loads := map[int64]float64{}
	add := func(id int64, err error) {
		var power *PowerLoadError
		if errors.As(err, &power) && power.AvailableMW == nil {
			loads[id] = power.RequiredMW
		}
	}
	add(firstSite, batch.first)
	for _, entry := range batch.others {
		add(entry.planetID, entry.err)
	}
	if len(loads) < 2 || len(loads) == len(batch.others)+1 {
		return policy, false
	}
	changed := false
	for _, site := range previous.Planets {
		if required, ok := loads[site.PlanetID]; ok {
			if next, applied := policy.withMeasuredPower(site, required); applied {
				policy, changed = next, true
			}
		}
	}
	if changed {
		policy.moves = policy.fixedBlockMoves(previous)
	}
	return policy, changed
}

// collectFactoryTails 归并能对回原工序的失败后缀与同批实测欠电。供电失败不产生制造切点。
func collectFactoryTails(first error, checked []siteLayoutCheck) error {
	var issue *FactoryPlacementError
	var load *PowerLoadError
	var storage *StorageSiteError
	if (!errors.As(first, &issue) || issue.MinimumPowerMW != 0) && (!errors.As(first, &load) || load.AvailableMW != nil) && !errors.As(first, &storage) {
		return first
	}
	cuts := map[int64]int{}
	loads := map[int64]float64{}
	var missingStorage resourceSite
	for _, job := range checked {
		if errors.As(job.err, &storage) && storage.ItemID > 0 {
			if missingStorage.planetID == 0 {
				missingStorage = resourceSite{job.input.PlanetID, storage.ItemID}
			}
			continue
		}
		if errors.As(job.err, &load) && load.AvailableMW == nil && finite(load.RequiredMW) && load.RequiredMW > 0 && job.input.Power != nil {
			loads[job.input.PlanetID] = load.RequiredMW
			continue
		}
		if !errors.As(job.err, &issue) || issue.MinimumPowerMW != 0 {
			continue
		}
		if n := len(job.input.BlockIDs); n == len(job.input.Plan.Productions) && issue.FirstUnplaced >= 0 && issue.FirstUnplaced < n {
			cuts[job.input.PlanetID] = issue.FirstUnplaced
		}
	}
	if (len(cuts) == 0 || len(cuts)+len(loads) < 2) && (missingStorage.planetID == 0 || len(cuts)+len(loads) == 0) {
		return first
	}
	batch := siteFeedbackBatch{first: first}
	var existing *siteFeedbackBatch
	if errors.As(first, &existing) {
		batch = *existing
	}
	batch.factoryCuts, batch.factoryPower, batch.storage = cuts, loads, missingStorage
	return &batch
}

// repairFactoryWorksites 先按原工地校准实测负荷，再固定成功前缀并迁移失败后缀。下一次全线核验同时检查新工地、配电与物流。
func repairFactoryWorksites(policy assignment, previous Result, batch *siteFeedbackBatch, planets map[int64]Planet, buildable []int64) (assignment, bool) {
	cuts := batch.factoryCuts
	if policy.retainedWorksites || len(cuts) == 0 || len(cuts)+len(batch.factoryPower) < 2 && batch.storage.planetID == 0 {
		return policy, false
	}
	next := policy
	next.moves = map[string]int64{}
	next.fullFactories = maps.Clone(policy.fullFactories)
	if next.fullFactories == nil {
		next.fullFactories = map[int64]bool{}
	}
	projected := previous
	projected.Planets = slices.Clone(previous.Planets)
	byID := map[int64]*PlanetPlan{}
	for i := range projected.Planets {
		site := &projected.Planets[i]
		byID[site.PlanetID] = site
		if required, found := batch.factoryPower[site.PlanetID]; found {
			next, _ = next.withMeasuredPower(*site, required)
		}
		if cut, found := cuts[site.PlanetID]; found {
			if cut < 0 || cut >= len(site.BlockIDs) || len(site.BlockIDs) != len(site.Plan.Productions) {
				return policy, false
			}
			next.fullFactories[site.PlanetID] = true
		}
		for _, block := range site.BlockIDs {
			next.moves[block] = site.PlanetID
		}
	}
	for _, site := range previous.Planets {
		cut, failed := cuts[site.PlanetID]
		if !failed {
			continue
		}
		move, ok := repairAssignment(next, projected, site.PlanetID, &FactoryPlacementError{FirstUnplaced: cut}, planets, buildable)
		if !ok {
			return policy, false
		}
		if spread, changed := distributeFactoryOverflow(move, projected, site.PlanetID, planets); changed {
			move = spread
		}
		for j, block := range site.BlockIDs[cut:] {
			dst := move.moves[block]
			next.moves[block] = dst
			if target := byID[dst]; target != nil {
				target.Plan.MachineCount += site.Plan.Productions[cut+j].MachineCount
			}
		}
	}
	return next, true
}

// withMeasuredPower 依据同星原合同的估算与实测比例调整供电。调用方决定是否迁移工序；本方法只复制电力修正表。
func (policy assignment) withMeasuredPower(site PlanetPlan, required float64) (assignment, bool) {
	if site.Power == nil {
		return policy, false
	}
	old := max(1, policy.powerMultipliers[site.PlanetID])
	planned := site.Power.RequiredMW
	if !finite(planned) || planned <= 0 || !finite(required) || required <= planned || !finite(old) {
		return policy, false
	}
	next := old * required / planned
	if !finite(next) || next <= old {
		return policy, false
	}
	policy.powerMultipliers = maps.Clone(policy.powerMultipliers)
	if policy.powerMultipliers == nil {
		policy.powerMultipliers = map[int64]float64{}
	}
	policy.powerMultipliers[site.PlanetID] = next
	return policy, true
}
