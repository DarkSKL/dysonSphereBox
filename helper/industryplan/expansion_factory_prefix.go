package industryplan

// 文件职责：同一扩产候选两次返回相同实物退件时，优先试搬一块受前缀变化影响的制造工序。
// 边界：只安排额外候选。工位、上下游与实测备用功率不保证新布局、输电或船队通过。

import (
	"reflect"
	"slices"
	"strings"

	"DysonSphereBox/helper/quant"
)

type retainedPrefixAttempt struct {
	site   PlanetPlan
	reason string
	tried  bool
}

type retainedPrefixRepair struct {
	seen map[int64]retainedPrefixAttempt
}

func (s *retainedPrefixRepair) offer(policy assignment, trial, prior Result, from int64, issue *FactoryPlacementError, planets map[int64]Planet) (assignment, string, bool) {
	if !policy.retainedWorksites || !prior.Verified || issue == nil || issue.Err == nil || issue.MinimumPowerMW != 0 {
		return policy, "", false
	}
	find := func(book Result) *PlanetPlan {
		for i := range book.Planets {
			if book.Planets[i].PlanetID == from {
				return &book.Planets[i]
			}
		}
		return nil
	}
	current, old := find(trial), find(prior)
	index := issue.FirstUnplaced
	if current == nil || old == nil || index < 0 || index >= len(current.BlockIDs) ||
		len(current.BlockIDs) != len(current.Plan.Productions) || len(old.BlockIDs) != len(old.Plan.Productions) {
		return policy, "", false
	}
	failed := current.BlockIDs[index]
	oldIndex := slices.Index(old.BlockIDs, failed)
	if failed == "" || oldIndex < 0 || old.Plan.Productions[oldIndex].MachineCount != current.Plan.Productions[index].MachineCount {
		return policy, "", false // 失败块自身新增或增台仍由原小范围修复处理。
	}
	oldRows := make(map[string]quant.Production, oldIndex)
	for j, id := range old.BlockIDs[:oldIndex] {
		oldRows[id] = old.Plan.Productions[j]
	}
	prefixChanged := !slices.Equal(current.BlockIDs[:index], old.BlockIDs[:oldIndex]) ||
		!reflect.DeepEqual(current.Plan.Productions[:index], old.Plan.Productions[:oldIndex])
	operationsChanged := !reflect.DeepEqual(current.Mines, old.Mines) || !reflect.DeepEqual(current.Power, old.Power) ||
		!reflect.DeepEqual(current.Ports, old.Ports) || !reflect.DeepEqual(current.OutboundFleet, old.OutboundFleet)
	if !prefixChanged || !operationsChanged {
		return policy, "", false
	}
	// 整星合同包含旧矿、塔口、配电与分工。失败序号随分块改变，仅忽略外层序号文本。
	reason := issue.Err.Error()
	if i := strings.Index(reason, "GEN_E_"); i >= 0 {
		reason = reason[i:]
	}
	last, ok := s.seen[from]
	if last.tried {
		return policy, "", false
	}
	if !ok || !reflect.DeepEqual(last.site, *current) || last.reason != reason {
		if s.seen == nil {
			s.seen = map[int64]retainedPrefixAttempt{}
		}
		s.seen[from] = retainedPrefixAttempt{site: *current, reason: reason}
		return policy, "", false
	}
	var candidates []int
	for j, id := range current.BlockIDs[:index] {
		row := current.Plan.Productions[j]
		previous, retained := oldRows[id]
		if id != "" && (!retained || row.MachineCount > previous.MachineCount) {
			candidates = append(candidates, j)
		}
	}
	// 先恢复被新增或增台的前缀。确无兼容承接点时，再试搬重复失败的旧块。
	candidates = append(candidates, index)
	for _, j := range candidates {
		block, row := current.BlockIDs[j], current.Plan.Productions[j]
		host := retainedPrefixHost(trial, prior, from, row, policy.fullFactories, planets)
		if host == 0 {
			continue
		}
		policy.moves = policy.fixedBlockMoves(trial)
		policy.moves[block] = host
		policy.verifyFirst = from
		last.tried = true
		s.seen[from] = last
		return policy, block, true
	}
	return policy, "", false
}

// retainedPrefixHost 仅选择同域已验、当档又通过且拥有该配方的制造星。额定机器功率只是保守的试排筛选。
func retainedPrefixHost(trial, prior Result, from int64, row quant.Production, full map[int64]bool, planets map[int64]Planet) int64 {
	mw := row.PowerMW
	if row.Capacity != nil {
		mw = max(mw, row.Capacity.PowerMW)
	}
	if !finite(mw) || mw < 0 {
		return 0
	}
	var host int64
	best := 0.0
	for _, site := range trial.Planets {
		id := site.PlanetID
		receipt, ok := trial.Actuals[id]
		_, inDomain := prior.Actuals[id]
		if id == from || full[id] || !planets[id].Buildable || !ok || !inDomain || receipt.Power == nil {
			continue
		}
		power := receipt.Power
		room := power.PowerMW + power.ExternalGridMW - power.RequiredMW
		if !finite(room) || room+1e-6 < mw || !slices.ContainsFunc(site.Plan.Productions, func(p quant.Production) bool {
			return p.RecipeID == row.RecipeID && p.MachineID == row.MachineID && p.MachineCount > 0
		}) {
			continue
		}
		flow := localFactoryFlow(factoryHostBalance(site), row)
		if !significant(flow) {
			continue
		}
		if host == 0 || flow > best || flow == best && preferFactoryHost(planets[from], planets[id], planets[host], nil) {
			host, best = id, flow
		}
	}
	return host
}
