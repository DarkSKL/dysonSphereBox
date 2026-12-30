package agent

// 文件职责：缓存 solve_production 生成的量化方案快照，供异步蓝图生成构造可信请求。
// 使用：tools_blueprint.go 在求解成功后登记，在启动生成时按 planId 读取副本。
// 边界：仅进程内保存最近 16 个方案副本，不发给前端或模型，不替代 factory.Service 的 plan 快照。

import (
	factoryHelper "DysonSphereBox/helper/factory"
	"DysonSphereBox/helper/quant"
)

// maxCachedPlans 职责：限制 Agent 侧方案缓存数量；使用：rememberPlan 淘汰最旧方案；边界：与 factory.Service 快照数量一致。
const maxCachedPlans = 16

// cachedProductionPlan 保存量化快照及求解时的研究站层数，生成时使用相同层数。
type cachedProductionPlan struct {
	plan    quant.Result
	maxLays int
}

// rememberPlan 保存量化结果独立副本。
// 使用：solve_production 成功后调用；边界：克隆失败或 PlanID 为空时静默忽略，后续生成会得到过期错误。
func (s *AgentService) rememberPlan(plan quant.Result, maxLays int) {
	if plan.PlanID == "" {
		return
	}
	snapshot, err := factoryHelper.CloneQuantPlan(plan)
	if err != nil {
		return
	}
	s.planMu.Lock()
	defer s.planMu.Unlock()
	if s.plans == nil {
		s.plans = map[string]cachedProductionPlan{}
	}
	if _, exists := s.plans[plan.PlanID]; !exists {
		s.planOrder = append(s.planOrder, plan.PlanID)
	}
	s.plans[plan.PlanID] = cachedProductionPlan{plan: snapshot, maxLays: maxLays}
	for len(s.planOrder) > maxCachedPlans {
		oldest := s.planOrder[0]
		s.planOrder = s.planOrder[1:]
		delete(s.plans, oldest)
	}
}

// cachedPlan 返回指定方案的独立副本。
// 使用：start_blueprint_generation 构造生成请求；边界：不存在或克隆失败返回 false。
func (s *AgentService) cachedPlan(planID string) (quant.Result, int, bool) {
	s.planMu.Lock()
	plan, ok := s.plans[planID]
	s.planMu.Unlock()
	if !ok {
		return quant.Result{}, 0, false
	}
	cloned, err := factoryHelper.CloneQuantPlan(plan.plan)
	if err != nil {
		return quant.Result{}, 0, false
	}
	return cloned, plan.maxLays, true
}
