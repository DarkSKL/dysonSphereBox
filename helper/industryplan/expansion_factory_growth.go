package industryplan

import "DysonSphereBox/helper/quant"

// repairRetainedFactoryGrowth 仅将本档新增或增台的失败块或其前缀增长块迁给另一已验工地。
// 这是待核验的额外分工，不改变既有工序、矿源或原星慢搜后备。
func repairRetainedFactoryGrowth(policy assignment, trial, prior Result, from int64, issue *FactoryPlacementError, planets map[int64]Planet) (assignment, string, bool) {
	if !policy.retainedWorksites || !prior.Verified || issue == nil || issue.MinimumPowerMW != 0 {
		return policy, "", false
	}
	var source *PlanetPlan
	for i := range trial.Planets {
		if trial.Planets[i].PlanetID == from {
			source = &trial.Planets[i]
			break
		}
	}
	index := issue.FirstUnplaced
	if source == nil || index < 0 || index >= len(source.BlockIDs) || len(source.BlockIDs) != len(source.Plan.Productions) {
		return policy, "", false
	}
	used := make(map[int64]bool, len(trial.Planets))
	blocked := make(map[int64]bool, len(trial.Planets))
	var eligible []int64
	for _, site := range trial.Planets {
		id := site.PlanetID
		used[id] = true
		_, verified := prior.Actuals[id]
		blocked[id] = !verified || id == from || policy.fullFactories[id]
		if !blocked[id] && planets[id].Buildable {
			eligible = append(eligible, id)
		}
	}
	var oldSizes map[string]int
	for _, site := range prior.Planets {
		if len(site.BlockIDs) != len(site.Plan.Productions) {
			return policy, "", false // 下档未知块身份，不猜本档是新增。
		}
		if site.PlanetID == from {
			oldSizes = make(map[string]int, len(site.BlockIDs))
			for i, block := range site.BlockIDs {
				oldSizes[block] = site.Plan.Productions[i].MachineCount
			}
		}
	}
	if oldSizes == nil || source.BlockIDs[index] == "" {
		return policy, "", false
	}
	for j := index; j >= 0; j-- {
		block, row := source.BlockIDs[j], source.Plan.Productions[j]
		if block == "" || row.MachineCount <= oldSizes[block] {
			continue
		}
		host := connectedFactoryDestination(from, []quant.Production{row}, trial, used, blocked, planets, eligible)
		if host != 0 {
			policy.moves = policy.fixedBlockMoves(trial)
			policy.moves[block] = host
			policy.verifyFirst = from
			return policy, block, true
		}
	}
	return policy, "", false
}
