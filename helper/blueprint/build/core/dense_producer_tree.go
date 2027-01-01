package build

// 文件职责：装配和提交单产物分流树。使用：机器行规划后将实际供给分配给各叶路线。边界：保留每条路线的物料、用途和流量身份。

import (
	"context"
	"fmt"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/utils/exact"
)

// buildDenseProducerSplitNode 职责：以至多三出口递归构造平衡物理树；使用：二三路一门及更多有限去向；边界：深度最多四、每门独立落位，不把长供给线绑回机器单元。
func (b *builder) buildDenseProducerSplitNode(ctx context.Context, group *denseProducerSplitGroup, leaves []*denseProducerSplitLeaf, units []denseSpatialUnit, groupID, depth int) (*denseProducerSplitNode, []denseSpatialUnit, error) {
	if ctx.Err() != nil {
		return nil, nil, previewContextError(ctx.Err())
	}
	if len(leaves) < 2 || depth >= 4 {
		return nil, nil, &blueprint.Error{Code: "GEN_E_LAYOUT", Message: "生产分流树超出有界分支预算"}
	}
	sizes := denseProducerSplitSizes(len(leaves))
	if group.row.nativeRatio {
		sizes = nativeRatioTreeSizes(len(leaves))
	}
	count := len(sizes)
	module, err := b.buildDenseProducerGate(ctx, count)
	if err != nil {
		return nil, nil, err
	}
	if module == nil || module.gate == nil || len(module.outputs) != count || len(module.outputSlots) != count || module.inputSlot < 0 || module.inputSlot > 3 {
		return nil, nil, &blueprint.Error{Code: "GEN_E_CONNECTIVITY", Message: "生产分流几何helper未返回真实设施"}
	}
	registered := map[*placed]bool{}
	for _, entity := range module.entities {
		if entity == nil || registered[entity] {
			return nil, nil, denseProducerSplitFailure("共享门实体为空或重复")
		}
		registered[entity] = true
	}
	if !registered[module.gate] {
		return nil, nil, denseProducerSplitFailure("共享门本体未登记为附件实体")
	}
	outlets := make([][]*placed, count)
	usedSlots := map[int8]bool{module.inputSlot: true}
	for i, slot := range module.outputSlots {
		if slot < 0 || slot > 3 || usedSlots[slot] {
			return nil, nil, denseProducerSplitFailure("共同角色picker返回重复或非法槽位")
		}
		usedSlots[slot] = true
		outlets[i] = module.outputs[slot]
	}
	node := &denseProducerSplitNode{gate: module.gate, assembly: module.gate.splitterGate, model: module.gate.record.ModelIndex, inputSlot: module.inputSlot, outputSlots: append([]int8{}, module.outputSlots...), entities: append([]*placed{}, module.entities...), intake: append([]*placed{}, module.input...), outlets: outlets, children: make([]*denseProducerSplitNode, count), links: make([]*transportRoute, count), leaves: make([]*denseProducerSplitLeaf, count)}
	if len(node.intake) < 2 || len(node.outlets) != count {
		return nil, nil, &blueprint.Error{Code: "GEN_E_CONNECTIVITY", Message: "生产分流附件缺少约定的真实端口"}
	}
	ports := []denseStreetPort{{item: group.item, input: true, head: node.intake[0], inner: node.intake[1]}}
	for _, outlet := range node.outlets {
		if len(outlet) < 2 {
			return nil, nil, &blueprint.Error{Code: "GEN_E_CONNECTIVITY", Message: "生产分流附件出口没有完整带头"}
		}
		ports = append(ports, denseStreetPort{item: group.item, head: outlet[len(outlet)-1], inner: outlet[len(outlet)-2]})
	}
	for _, path := range append([][]*placed{node.intake}, node.outlets...) {
		for _, entity := range path {
			if entity == nil || !registered[entity] {
				return nil, nil, denseProducerSplitFailure("共享门接带未登记为真实附件实体")
			}
		}
	}
	units = append(units, denseSpatialUnit{entities: node.entities, ports: ports})
	at := 0
	for i := 0; i < count; i++ {
		n := sizes[i]
		part := leaves[at : at+n]
		at += n
		outlet := node.outlets[i]
		if n == 1 {
			leaf := part[0]
			node.leaves[i] = leaf
			leaf.node, leaf.outlet = node, i
			source := leaf.source
			source.start = outlet[len(outlet)-1]
			source.path = append([]*placed{}, outlet...)
			source.filters = nil
			if source.to == nil {
				source.boundary = source.start
			}
			continue
		}
		child, next, err := b.buildDenseProducerSplitNode(ctx, group, part, units, groupID, depth+1)
		if err != nil {
			return nil, nil, err
		}
		units = next
		node.children[i] = child
		rate := exact.Zero()
		for _, leaf := range part {
			rate = exact.Add(rate, leaf.rate)
		}
		wire := b.denseProducerWire(group, outlet[len(outlet)-1], child.intake[0], rate, fmt.Sprintf("producer-join:%d:%d:%d", groupID, len(b.denseProducerSplits.wires), i))
		node.links[i] = wire
		b.denseProducerSplits.wires = append(b.denseProducerSplits.wires, wire)
	}
	return node, units, nil
}

// denseProducerSplitSizes 职责：按最少门预算平衡连续叶份额；使用：二三叶一门、更多最多三子树；边界：N叶恰用floor(N/2)门且保持原份额顺序，不用平均叶数造成额外二出口门。
func denseProducerSplitSizes(leaves int) []int {
	if leaves <= 3 {
		sizes := make([]int, leaves)
		for i := range sizes {
			sizes[i] = 1
		}
		return sizes
	}
	budget := leaves/2 - 1
	sizes := make([]int, 3)
	for i := range sizes {
		gates := budget / 3
		if i < budget%3 {
			gates++
		}
		sizes[i] = 2*gates + 1
	}
	if leaves%2 == 0 {
		largest := 0
		for i := 1; i < len(sizes); i++ {
			if sizes[i] > sizes[largest] {
				largest = i
			}
		}
		sizes[largest]--
	}
	return sizes
}

// denseProducerSplitRoutes 职责：公开本候选真实辅助接线给空间与公共路由；使用：公共路线汇总；边界：不加入规范净流边。
func (b *builder) denseProducerSplitRoutes() []*transportRoute {
	if b.denseProducerSplits == nil {
		return nil
	}
	routes := []*transportRoute{}
	var appendChildren func(*denseProducerSplitNode)
	appendChildren = func(node *denseProducerSplitNode) {
		if node == nil {
			return
		}
		for i, child := range node.children {
			if child != nil {
				routes = append(routes, node.links[i])
				appendChildren(child)
			}
		}
	}
	for _, group := range b.denseProducerSplits.groups {
		if group.feed != nil {
			routes = append(routes, group.feed)
		}
		appendChildren(group.root)
	}
	return routes
}

// denseProducerLeafFor 职责：在canonical展开前后取得同一物理叶证明；使用：直接出货终检；边界：未登记的多去向不能借此放行。
func (b *builder) denseProducerLeafFor(route *transportRoute) *denseProducerSplitLeaf {
	if b.denseProducerSplits == nil {
		return nil
	}
	if leaf := b.denseProducerSplits.bySource[route]; leaf != nil {
		return leaf
	}
	if plan := b.denseMaterialNetworks; plan != nil {
		if binding, ok := plan.bindings[route]; ok {
			return b.denseProducerSplits.bySource[binding.source]
		}
	}
	return nil
}

// commitDenseProducerSplits 职责：将根线和真实分流树前缀交给原物理份额；使用：公共路由后、消费网络canonical展开前；边界：不复制实体、不重复登记辅助线净流，也不重写原始来源和消费者。
func (b *builder) commitDenseProducerSplits() error {
	plan := b.denseProducerSplits
	if plan == nil || plan.committed {
		return nil
	}
	for _, group := range plan.groups {
		if err := b.checkGeneration("生产分流树提交"); err != nil {
			return err
		}
		if group.root == nil || len(group.root.intake) < 2 || group.feed == nil || len(group.feed.path) < 2 || group.feed.path[0] != group.head || group.feed.path[len(group.feed.path)-1] != group.root.intake[0] {
			return &blueprint.Error{Code: "GEN_E_CONNECTIVITY", Message: "生产分流根线未真实连接"}
		}
		if err := b.commitDenseProducerNode(group, group.root, group.feed.path); err != nil {
			return err
		}
	}
	plan.committed = true
	return nil
}

// commitDenseProducerNode 职责：按真实根线、门输入、出口和子树路线构造唯一公共前缀；使用：递归提交；边界：前缀不包含本叶route.path已有的出口带，避免容量重复计数。
func (b *builder) commitDenseProducerNode(group *denseProducerSplitGroup, node *denseProducerSplitNode, prefix []*placed) error {
	if node == nil || len(node.intake) < 2 || len(node.links) != len(node.outlets) || len(node.children) != len(node.outlets) || len(node.leaves) != len(node.outlets) || len(group.row.line.outputForItem(group.item)) == 0 {
		return denseProducerSplitFailure("提交树节点或原出货轨缺失")
	}
	prefix = append(append(append([]*placed{}, prefix...), node.intake[1:]...), node.gate)
	for i, outlet := range node.outlets {
		if len(outlet) < 2 {
			return denseProducerSplitFailure("提交树出口接带缺失")
		}
		if leaf := node.leaves[i]; leaf != nil {
			leaf.prefix = append([]*placed{}, prefix...)
			leaf.source.sharedPath = append(append([]*placed{}, prefix...), group.row.line.outputForItem(group.item)[1:]...)
			continue
		}
		wire, child := node.links[i], node.children[i]
		if wire == nil || child == nil || len(child.intake) < 2 || len(wire.path) < 2 || wire.path[0] != outlet[len(outlet)-1] || wire.path[len(wire.path)-1] != child.intake[0] {
			return &blueprint.Error{Code: "GEN_E_CONNECTIVITY", Message: "生产分流子树没有真实逐带连接"}
		}
		next := append(append(append([]*placed{}, prefix...), outlet...), wire.path[1:]...)
		if err := b.commitDenseProducerNode(group, child, next); err != nil {
			return err
		}
	}
	return nil
}

// preserveDenseProducerSplits 职责：保护真实门附件、根线及物理树连接不被普通带尾裁剪；使用：全场排布和终检前裁尾；边界：不保护源机器轨道的原无用长尾。
func (b *builder) preserveDenseProducerSplits(required map[*placed]bool) {
	if b.denseProducerSplits == nil {
		return
	}
	var protect func(*denseProducerSplitNode)
	protect = func(node *denseProducerSplitNode) {
		if node == nil {
			return
		}
		for _, p := range node.entities {
			required[p] = true
		}
		for _, child := range node.children {
			protect(child)
		}
	}
	for _, group := range b.denseProducerSplits.groups {
		required[group.head] = true
		protect(group.root)
	}
	for _, wire := range b.denseProducerSplits.wires {
		required[wire.start], required[wire.end] = true, true
		for _, p := range wire.path {
			required[p] = true
		}
	}
}
