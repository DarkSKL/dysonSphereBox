package build

// 文件职责：给不同工序共用的余量产品及其上游配置连续主带，避免旁挂取放臂和满带分支争抢货物。
// 使用：授权原生窗口中的监测塔排和为原生装配保留分拣器的配送排。
// 边界：每个原始规格仍可独立装配，实际拆行的毛量、所选单层带和实体槽位都要复核。

import "DysonSphereBox/utils/exact"

// branchBufferPlan 职责：按生产行所属工序冻结可用的直通物料；使用：单次候选及该候选的终检；边界：不向其他候选写回。
type branchBufferPlan struct {
	// byOwner 只登记共享产物及其上游，其他余量工序仍走既有旁挂结构。
	byOwner map[int]int
}

// sharedBranchBuffers 职责：从共享固体余量产物沿物料需求反向标记上游；使用：枚举和单候选执行前校验。
// 边界：只穿过有效内部边，满载工序可传递依赖但不改变其缓存；同一工序被重复引用时只入队一次。
func (input *PreparedInput) sharedBranchBuffers() *branchBufferPlan {
	if input == nil {
		return nil
	}
	r := input.request
	if (r.Mode < 2 || r.Mode > 4) || r.Density != densityDense || !r.Setting.DisableVerticalBelts || !r.Setting.EnableFlowMonitor || r.SurfaceLayout == nil || r.SurfaceLayout.Mode != "explicitTropic" || r.Mode != 2 && !r.SurfaceLayout.ExpandAdjacent {
		return nil
	}
	demands := input.bufferDemands()
	var pending []string
	marked := map[string]bool{}
	for id, d := range demands {
		if d.split {
			pending = append(pending, id)
			marked[id] = true
		}
	}
	if len(pending) == 0 {
		return nil
	}
	upstream := map[string][]string{}
	for _, e := range input.graph.Edges {
		if e.FlowKind == "internal" && e.SourceNodeID != "" && e.TargetNodeID != "" && exact.IsPositive(edgeAmount(e)) {
			upstream[e.TargetNodeID] = append(upstream[e.TargetNodeID], e.SourceNodeID)
		}
	}
	plan := &branchBufferPlan{byOwner: map[int]int{}}
	for len(pending) > 0 {
		id := pending[0]
		pending = pending[1:]
		if d, ok := demands[id]; ok && d.first != "" {
			plan.byOwner[d.owner] = d.item
		}
		for _, source := range upstream[id] {
			if !marked[source] {
				marked[source] = true
				pending = append(pending, source)
			}
		}
	}
	return plan
}

// useBranchBuffers 职责：将已验证的供应链交给当前装配；使用：创建候选之后、工序拆行之前；边界：复制策略，不可修改其他装配的快照。
func (b *builder) useBranchBuffers(plan *branchBufferPlan) {
	policy := *b.policy
	policy.branchBuffers = plan
	b.policy = &policy
}

// distributorBranchSeed 职责：从已枚举的原生配送预留规格派生一次连续主带首试。
// 使用：正式编号和装配前。边界：沿用组和原生预留，不混入分离式配送、独立箱组或接地备用。
func distributorBranchSeed(input *PreparedInput, specs []DistributorCandidateSpec) []DistributorCandidateSpec {
	if input.sharedBranchBuffers() == nil {
		return specs
	}
	var initial []DistributorCandidateSpec
	for _, s := range specs {
		if s.BranchBuffers {
			return specs
		}
		if s.Topology == DistributorDenseBlackbox && s.NativeReserve && !s.Ground && !s.LargeField && !s.Street {
			s.BranchBuffers = true
			initial = append(initial, s)
		}
	}
	if len(initial) == 0 {
		return specs
	}
	return append(initial, specs...)
}
