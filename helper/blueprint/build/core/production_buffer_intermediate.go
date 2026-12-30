package build

// 文件职责：给共享半成品留出有余量的连续主带，避免旁挂箱臂在下游争用时重复取放。
// 使用：从规范图识别多工序共享负荷余量，按实际行流量复核单层过货和原生叠放。
// 边界：不修改终端成品和储液罐策略，不依赖初始库存。任一新增规格失败仍可使用原候选。

import (
	"DysonSphereBox/helper/transport"
	"DysonSphereBox/utils/exact"
)

// permitsIntermediateStackedBuffer 职责：在所有去向都属于同一中间物且主带可独立过货时允许直通叠箱。
// 使用：实际行装配和冻结后的物流验收。边界：按整排毛量验收，拒绝无供料、喷涂、回流或混合出口。
func (b *builder) permitsIntermediateStackedBuffer(buffer *productionBuffer) bool {
	if !b.setting.EnableIntermediateBuffer || b.setting.UseMixed || b.setting.StationInputPilerLevel > 1 ||
		b.policy == nil || buffer == nil || bufferFluid(buffer.item) {
		return false
	}
	row, item := buffer.row, buffer.item
	if row == nil || len(row.outputs) == 0 || row.count <= 0 || row.count > row.info.MachineCount || row.info.IncreasePoints != 0 || len(row.recipe.Results) != 1 || row.recipe.Results[0] != item ||
		recipeHasMachineRecycle(row.recipe) || len(row.recycles) != 0 || row.selfSpray != nil || row.info.facts == nil {
		return false
	}
	if b.policy.mode == 1 {
		if !b.policy.connectedRows.intermediateStacks {
			return false
		}
	} else if b.policy.mode < 2 || b.policy.mode > 4 || b.policy.branchBuffers == nil || b.policy.branchBuffers.byOwner[row.owner] != item {
		return false
	}
	full := row.info.facts.RowConfiguredGrossOutput(item, row.count)
	capacity, err := transport.BeltCapacityRat(b.setting.BeltLv)
	if err != nil || !exact.IsPositive(buffer.rate) || !exact.Equal(buffer.rate, full) || exact.Cmp(full, capacity) > 0 {
		return false
	}
	total := exact.Zero()
	for _, route := range row.outputs {
		if route == nil || route.from != row || route.to == nil || route.to == row || route.edge.FlowKind != "internal" || route.edge.ItemID != item || route.edge.ConsumptionTier > 0 || !exact.IsPositive(route.rate) {
			return false
		}
		total = exact.Add(total, route.rate)
	}
	expected := row.info.netOutputs[item]
	if !exact.IsPositive(expected) || exact.Cmp(total, full) >= 0 {
		return false
	}
	return exact.Equal(total, exact.Mul(expected, exact.Frac(int64(row.count), int64(row.info.MachineCount))))
}

// sharedBufferLoad 职责：判定部分负荷的固体中间物是否分送不同工序，同一去向有无跨带需求。
// 使用：从已冻结的节点编号查生产实例，每条边只检查一次。边界：同一工序的重复边不增加去向，出口、混流及消费级联不参与。
func (input *PreparedInput) sharedBufferLoad() (shared, parallel bool) {
	if input == nil || input.request.Mode != 1 {
		return false, false
	}
	for _, d := range input.bufferDemands() {
		if d.split {
			shared = true
			parallel = parallel || d.wide
		}
	}
	return
}

// bufferDemand 职责：保存一个有余量固体产物的工序和去向；使用：直连和独立物流候选；边界：发现外送就丢弃整项。
type bufferDemand struct {
	// owner 和 item 均来自冻结的生产节点，拆行仍指向同一个工序。
	owner, item int
	// first 保存首个消费节点；split 和 wide 分别表示不同去向、单边需求超过带额定。
	first       string
	split, wide bool
}

// bufferDemands 职责：筛选余量、物料一致且仅内部消耗的生产节点。
// 使用：取候选供应关系和判定分支资格。边界：仅筛选规范节点，真实行流量在装配后另验。
func (input *PreparedInput) bufferDemands() map[string]bufferDemand {
	if input == nil || input.graph == nil || input.policy == nil || input.policy.separateBelts {
		return nil
	}
	r := input.request
	if !r.Setting.EnableIntermediateBuffer || r.Setting.UseMixed || r.Setting.StationInputPilerLevel > 1 || len(r.productions) < 3 || hasCascadeOutputs(input.graph) {
		return nil
	}
	capacity, err := transport.BeltCapacityRat(r.Setting.BeltLv)
	if err != nil {
		return nil
	}
	origins := map[string]bufferDemand{}
	for _, node := range input.graph.Nodes {
		if node.Kind != "production" || node.ProductionIndex < 0 || node.ProductionIndex >= len(r.productions) {
			continue
		}
		p := r.productions[node.ProductionIndex]
		item := node.ItemID
		if p.facts == nil || p.IncreasePoints != 0 || len(p.Outputs) != 1 || p.Outputs[0].ItemID != item || bufferFluid(item) || !exact.IsPositive(p.netOutputs[item]) ||
			!exact.IsPositive(p.facts.ConfiguredNetOutputs[item]) || exact.Cmp(p.netOutputs[item], p.facts.ConfiguredNetOutputs[item]) >= 0 {
			continue
		}
		origins[node.ID] = bufferDemand{item: item, owner: node.ProductionIndex}
	}
	for _, edge := range input.graph.Edges {
		d, ok := origins[edge.SourceNodeID]
		if !ok {
			continue
		}
		amount := edgeAmount(edge)
		if edge.FlowKind != "internal" || edge.ItemID != d.item || edge.SourceNodeID == edge.TargetNodeID || edge.TargetNodeID == "" || !exact.IsPositive(amount) {
			delete(origins, edge.SourceNodeID)
			continue
		}
		d.wide = d.wide || exact.Cmp(amount, capacity) > 0
		if d.first == "" {
			d.first = edge.TargetNodeID
		} else if d.first != edge.TargetNodeID {
			d.split = true
		}
		origins[edge.SourceNodeID] = d
	}
	return origins
}

// canUseIntermediateStacks 职责：约束直通缓存首试使用的基础布局。
// 使用：枚举和单候选执行共用。边界：精修仅沿用原规格，不借此启用街区、额外设备或混料网络。
func (input *PreparedInput) canUseIntermediateStacks(s ConnectedCandidateSpec) bool {
	want := ConnectedCandidateSpec{Limit: s.Limit, GlobalPower: s.GlobalPower, Horizontal: s.Horizontal, Compact: s.Compact, IntermediateStacks: s.IntermediateStacks,
		ObjectiveBound: s.ObjectiveBound, ProductionPacking: s.ProductionPacking, LegacyInputs: s.LegacyInputs}
	if input.request.Density == densityDense {
		if s.DenseSpan <= 0 {
			return false
		}
		want.DenseSpan = s.DenseSpan
		if s.DenseOrder == 3 {
			want.DenseOrder = 3
			if s.ProducerSplits {
				want.ProducerSplits = true
				want.SplitterModel = s.SplitterModel
			} else {
				want.Refine = true
			}
		}
	}
	return s == want && s.Limit > 0
}

// firstIntermediateStacks 职责：优先尝试直通半成品缓存，保留原候选及其顺序。
// 使用：跨带供给先拆短排以减少同一出口的争用，其余优先减少重复模块，再试已有分支主带。
// 边界：只派生已经存在的规格，不补造已关闭的分流、微调或集中入口方案。
func (input *PreparedInput) firstIntermediateStacks(specs []ConnectedCandidateSpec) []ConnectedCandidateSpec {
	shared, parallel := input.sharedBufferLoad()
	if !shared {
		return specs
	}
	short, long, branch := -1, -1, -1
	for i, s := range specs {
		if s.LegacyInputs {
			break
		}
		if s.IntermediateStacks || s.ProductionPacking != (ProductionPackingOptions{}) || !input.canUseIntermediateStacks(s) {
			continue
		}
		switch {
		case s.ProducerSplits:
			if branch < 0 || s.DenseSpan > specs[branch].DenseSpan {
				branch = i
			}
		case s.Refine:
			if long < 0 || s.DenseSpan > specs[long].DenseSpan {
				long = i
			}
		default:
			if short < 0 || s.DenseSpan < specs[short].DenseSpan {
				short = i
			}
		}
	}
	first := long
	if first < 0 || parallel && short >= 0 {
		first = short
	}
	var seeds []ConnectedCandidateSpec
	for _, i := range []int{first, branch} {
		if i >= 0 {
			s := specs[i]
			s.IntermediateStacks = true
			seeds = append(seeds, s)
		}
	}
	if len(seeds) == 0 {
		return specs
	}
	return append(seeds, specs...)
}

// configureIntermediateStacks 职责：为共享半成品直通候选隔离行策略和入口坡道。
// 使用：通过规格校验后、正式装配前。边界：仅在本候选有监测直段时保留缓坡进深，用户开关和原有候选不变。
func (b *builder) configureIntermediateStacks() {
	policy := *b.policy
	policy.connectedRows.intermediateStacks = true
	b.policy = &policy
	if b.policy.density == densityDense && b.setting.EnableFlowMonitor {
		b.setting.DisableVerticalBelts = true
	}
}
