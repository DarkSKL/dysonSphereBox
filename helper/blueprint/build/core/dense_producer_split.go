package build

// 文件职责：把单产物机器行的多去向二次过滤拆成独立真实分流附件。
// 使用：私有密铺候选在机器行之后、全局接线之前调用；边界：不处理多产物和任何回流，不猜测分流器型号、端口位置或净空。

import (
	"context"
	"fmt"

	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// denseProducerSplittersKey 职责：隔离真实生产出货树候选；使用：候选context显式启用；边界：缺省保留原带间过滤结构。
type denseProducerSplittersKey struct{}

// denseProducerSplitPlan 职责：保存物理源、辅助接线与规范路线对应关系；使用：装配、提交和终检；边界：辅助根线不重复记为规范净流。
type denseProducerSplitPlan struct {
	groups     []*denseProducerSplitGroup
	bySource   map[*transportRoute]*denseProducerSplitLeaf
	wires      []*transportRoute
	committed  bool
	identities map[*transportRoute]denseProducerRouteIdentity
}

// denseProducerRouteIdentity 职责：冻结物理和规范份额的来源、消费者与净流；使用：canonical展开前后复核；边界：不冻结由公共路由生成的空间坐标。
type denseProducerRouteIdentity struct {
	leaf     *denseProducerSplitLeaf
	edge     quant.FlowEdge
	rate     materialRate
	from, to *transportRow
	role     productionInputRole
}

// denseProducerSplitGroup 职责：保存一个原机器行的真实单产物出货树；使用：根供给与满负荷带宽证明；边界：不改变原机器行、生产设备或原规范边。
type denseProducerSplitGroup struct {
	row                 *transportRow
	item                int
	head                *placed
	root                *denseProducerSplitNode
	feed                *transportRoute
	leaves              []*denseProducerSplitLeaf
	planned, configured materialRate
	feeds               []*placed
}

// denseProducerSplitNode 职责：保存一个真实分流附件及逐出口后继；使用：有界平衡树和拓扑复核；边界：一个出口只对应一个子节点或原物理叶路线。
type denseProducerSplitNode struct {
	gate        *placed
	assembly    *splitterGateAssembly
	model       int16
	inputSlot   int8
	outputSlots []int8
	entities    []*placed
	intake      []*placed
	outlets     [][]*placed
	children    []*denseProducerSplitNode
	links       []*transportRoute
	leaves      []*denseProducerSplitLeaf
}

// denseProducerSplitLeaf 职责：固定物理叶路线的身份与根到叶证据；使用：canonical展开前后重新绑定；边界：rate、edge、from、to和用途不得因分流而改变。
type denseProducerSplitLeaf struct {
	group    *denseProducerSplitGroup
	source   *transportRoute
	edge     quant.FlowEdge
	rate     materialRate
	from, to *transportRow
	node     *denseProducerSplitNode
	outlet   int
	prefix   []*placed
}

// planDenseProducerSplit 职责：登记可替换二次带间过滤的真实物理去向；使用：attachFilteredOutputs的独立分支；边界：不创建半成品设施，多产物、回流、自供剂和单去向均保留原实现。
func (b *builder) planDenseProducerSplit(row *transportRow) (bool, error) {
	if b.setting.EnableIntermediateBuffer {
		return false, nil
	}
	if row == nil || !b.denseSpatial || b.generationCtx == nil || b.policy != nil && b.policy.density != densityDense && !row.nativeRatio {
		return false, nil
	}
	enabled, _ := b.generationCtx.Value(denseProducerSplittersKey{}).(bool)
	if !enabled && !row.nativeRatio || len(row.recipe.Results) != 1 || len(row.outputs) < 2 || len(row.outputs) > 81 || recipeHasMachineRecycle(row.recipe) || len(row.recycles) > 0 || row.selfSpray != nil {
		return false, nil
	}
	item := row.recipe.Results[0]
	if productionSprayItem(row.info) == item {
		return false, nil
	}
	for _, route := range row.outputs {
		if route == nil || route.from != row || route.edge.ItemID != item {
			return false, nil
		}
	}
	capacity := row.info.Capacity
	if capacity == nil || capacity.Basis != quant.ProductionCapacityBasisConfiguredFullLoad || row.info.MachineCount <= 0 {
		return true, transportAllocationError(row.outputs[0].edge, exact.Zero(), "生产分流缺少配置满负荷毛流")
	}
	full := row.info.facts.RowConfiguredGrossOutput(item, row.count)
	head := row.line.outputForItem(item)
	if len(head) == 0 || !exact.IsPositive(full) || exact.Cmp(full, b.logistics.beltCapacity) > 0 {
		return true, transportAllocationError(row.outputs[0].edge, full, "生产分流根带超过所选带宽或缺少真实输出轨")
	}
	if b.denseProducerSplits == nil {
		b.denseProducerSplits = &denseProducerSplitPlan{bySource: map[*transportRoute]*denseProducerSplitLeaf{}}
	}
	group := &denseProducerSplitGroup{row: row, item: item, head: head[0], configured: full}
	band, machines := map[*placed]bool{}, map[*placed]bool{}
	for _, p := range head {
		band[p] = true
	}
	for _, p := range row.line.machines {
		machines[p] = true
	}
	for _, p := range row.line.all {
		if machines[p.input] && band[p.output] {
			group.feeds = append(group.feeds, p)
		}
	}
	for _, route := range row.outputs {
		if !exact.IsPositive(route.rate) || b.denseProducerSplits.bySource[route] != nil {
			return true, transportAllocationError(route.edge, route.rate, "生产分流物理份额无效或被重复登记")
		}
		leaf := &denseProducerSplitLeaf{group: group, source: route, edge: route.edge, rate: route.rate, from: route.from, to: route.to}
		group.leaves = append(group.leaves, leaf)
		group.planned = exact.Add(group.planned, route.rate)
		b.denseProducerSplits.bySource[route] = leaf
	}
	want := exact.MustQuo(exact.Mul(row.info.netOutputs[item], exact.Int(int64(row.count))), exact.Int(int64(row.info.MachineCount)))
	if len(group.feeds) == 0 || !exact.Equal(group.planned, want) || exact.Cmp(group.planned, full) > 0 {
		return true, transportAllocationError(row.outputs[0].edge, group.planned, "生产分流缺少机器出货臂或份额不等于原行净出货")
	}
	b.denseProducerSplits.groups = append(b.denseProducerSplits.groups, group)
	return true, nil
}

// prepareDenseProducerSplitters 职责：把已登记物理去向建立为独立附件单元和真实根线；使用：共享消费轨准备后、全场落位之前；边界：gate几何仅由三模式共享helper提供，失败拒绝整个候选。
func (b *builder) prepareDenseProducerSplitters(ctx context.Context, units []denseSpatialUnit) ([]denseSpatialUnit, error) {
	if b.denseProducerSplits == nil {
		return units, nil
	}
	owner := b.owner
	b.owner = -1
	defer func() { b.owner = owner }()
	for i, group := range b.denseProducerSplits.groups {
		if b.denseProducerSplits.identities == nil {
			b.denseProducerSplits.identities = map[*transportRoute]denseProducerRouteIdentity{}
		}
		for _, leaf := range group.leaves {
			// 消费单元已完整装配；先给独立门的空间评分真实目标，后续塔口/共享出口仍可重绑end。
			if leaf.source.to != nil && leaf.source.end == nil {
				leaf.source.end = leaf.source.to.inputEndpoint(leaf.source.edge.ItemID, leaf.source.inputRole)
			}
			leaf.to = leaf.source.to
			b.rememberDenseProducerRoute(leaf.source, leaf)
			if plan := b.denseMaterialNetworks; plan != nil {
				for _, route := range plan.members[leaf.source] {
					b.rememberDenseProducerRoute(route, leaf)
				}
			}
		}
		root, next, err := b.buildDenseProducerSplitNode(ctx, group, group.leaves, units, i, 0)
		if err != nil {
			return nil, err
		}
		units = next
		group.root = root
		group.feed = b.denseProducerWire(group, group.head, root.intake[0], group.planned, fmt.Sprintf("producer-root:%d", i))
		b.denseProducerSplits.wires = append(b.denseProducerSplits.wires, group.feed)
	}
	return units, nil
}

// rememberDenseProducerRoute 职责：保存一份原规范或聚合物理路线身份；使用：几何准备完成、全局接线之前；边界：只登记本树拥有的来源，不修改规范图。
func (b *builder) rememberDenseProducerRoute(route *transportRoute, leaf *denseProducerSplitLeaf) {
	b.denseProducerSplits.identities[route] = denseProducerRouteIdentity{leaf: leaf, edge: route.edge, rate: route.rate, from: route.from, to: route.to, role: route.inputRole}
}

// denseProducerWire 职责：建立待公共路由器完成的真实辅助线；使用：机器到根及树间连接；边界：只用代理表示辅助入口，不替换规范叶路线原来源或消费者。
func (b *builder) denseProducerWire(group *denseProducerSplitGroup, start, end *placed, rate materialRate, id string) *transportRoute {
	proxy := &transportRow{owner: -1, inputs: map[int]*placed{group.item: end}}
	return &transportRoute{edge: quant.FlowEdge{ID: id, ItemID: group.item, FlowKind: "internal"}, rate: rate, from: group.row, to: proxy, start: start, end: end, path: []*placed{start}}
}
