package build

// 文件职责：按实际取放带节点为工序间连线提供一组等价接入点。
// 使用：两排朝向已固定，但尚未建立连接时，同时选择源、目的端和必须留在排内的连续轨道。
// 边界：仅允许已证明独占的零偏移轨，不动任何分拣器、建筑、喷涂、外口及共享物料。

import (
	"context"
	"math"
	"slices"
)

// conveyorDock 职责：保存原轨允许采用的一个接线头。使用：按从外端向首个必留实物收缩的距离计价。边界：零号方案保持原状。
type conveyorDock struct {
	port   westBoundaryHead
	clip   int
	length float64
}

// availableConveyorDocks 职责：从已确认独占的真实轨道中枚举可沿轨收回的端点。使用：首个服务点本身必须保留。边界：不跨越机器取放、物料标记或已登记的生产速率。
func availableConveyorDocks(p westBoundaryHead, rail *westBoundaryRail, fixed map[*placed]bool, out *[5]conveyorDock) []conveyorDock {
	out[0] = conveyorDock{port: p}
	if rail == nil || rail.fixed || rail.contact == nil || len(rail.track) == 0 || rail.track[0] != p.head {
		return out[:1]
	}
	n := 1
	for n < min(len(rail.track), len(out)) {
		prev := rail.track[n-1]
		if fixed[prev] || prev == rail.rate || prev == rail.contact {
			break
		}
		head := rail.track[n]
		d := westBoundaryHead{head: head}
		if n+1 < len(rail.track) {
			d.inner = rail.track[n+1]
		}
		distance := math.Hypot(head.a.x-prev.a.x, head.a.y-prev.a.y)
		out[n] = conveyorDock{d, n, out[n-1].length + distance}
		n++
	}
	return out[:n]
}

// chooseConveyorDocks 职责：把机排内延伸与机排之间带路纳入同一估价。使用：独立的两个轨端同时择位。边界：只接受有实际节省的合法间距，等价时保留现有轨端。
func chooseConveyorDocks(from, to []conveyorDock) (int, int) {
	best := connectionCost(from[0].port, to[0].port)
	first, second := 0, 0
	for _, a := range from {
		for _, b := range to {
			if a.clip+b.clip == 0 {
				continue
			}
			p, q := a.port.head.a, b.port.head.a
			if math.Hypot(p.x-q.x, p.y-q.y) < .5-1e-6 {
				continue
			}
			score := connectionCost(a.port, b.port) - a.length - b.length
			if score < best-.25 {
				best, first, second = score, a.clip, b.clip
			}
		}
	}
	return first, second
}

// takeDock 职责：用缩短后的轨头重建尚未装配的行内物料带。使用：同步实物端口、生产行、逻辑路径和输出共享段。边界：不重写任何已经连出的跨排带。
func (rail *westBoundaryRail) takeDock(n int, removed map[*placed]bool) {
	if n == 0 {
		return
	}
	r, row := rail.route, rail.row
	track := rail.track[n:]
	old, head := rail.track[0], track[0]
	for _, belt := range rail.track[:n] {
		removed[belt] = true
	}
	if rail.label != nil && removed[rail.label] {
		head.record.Parameters, rail.label.record.Parameters = rail.label.record.Parameters, nil
	}
	if rail.input >= 0 {
		row.line.inputs[rail.input] = track
		row.inputs[r.edge.ItemID], row.inputStubs[r.edge.ItemID] = head, track[:1:1]
		r.end = head
		return
	}
	head.output = nil
	head.record.OutputToSlot = 0
	if r.boundary == old {
		r.boundary = head
	}
	if len(row.line.output) > 0 && row.line.output[0] == old {
		row.line.output = track
	}
	for i, output := range row.line.outputs {
		if len(output) > 0 && output[0] == old {
			row.line.outputs[i] = track
		}
	}
	r.start, r.path[0] = head, head
	r.sharedPath = slices.Clone(track[1:])
}

// releaseInputTail 职责：在换端完成后重新确定机器排实际占用的物料轨。
// 使用：在分配跨排通道前回收最后一个取料点之后的旧入口。边界：仅处理已验证独占的完整输入轨，任何受保护节点、异路引用或库存标记均阻止删除。
func (rail *westBoundaryRail) releaseInputTail(fixed, removed map[*placed]bool) bool {
	if rail == nil || rail.route == nil || rail.fixed || rail.input < 0 || rail.contact == nil || rail.row == nil || rail.row.line == nil || rail.input >= len(rail.row.line.inputs) {
		return false
	}
	track := rail.track
	last := slices.Index(track, rail.contact)
	if last < 0 || last+1 >= len(track) || !slices.Equal(track, rail.row.line.inputs[rail.input]) {
		return false
	}
	// 只有换端后已把接驳短带并入生产轨的行才具备这个对应关系。
	stub := rail.row.inputStubs[rail.route.edge.ItemID]
	if len(stub) != 1 || stub[0] != track[0] {
		return false
	}
	for _, p := range track[last+1:] {
		if fixed[p] || p == rail.rate || p == rail.label || p.productionRate != nil || len(p.record.Parameters) != 0 {
			return false
		}
	}
	for _, p := range track[last+1:] {
		removed[p] = true
	}
	rail.contact.output = nil
	rail.contact.record.OutputToSlot = 0
	rail.track = track[: last+1 : last+1]
	rail.row.line.inputs[rail.input] = rail.track
	return true
}

// independentDockLink 职责：辨认两个不同机排间无需复用或分流的接线。
// 使用：在轨道独占证明之前及选择接线头时核对。边界：保护合流、优先门、直递、过滤、级联和外部接口。
func (r *transportRoute) independentDockLink() bool {
	return r != nil && r.edge.FlowKind == "internal" && r.boundary == nil && r.from != nil && r.to != nil && r.from != r.to &&
		r.from.line != nil && r.to.line != nil && r.routingEntry == nil && r.cascade == nil && r.priorityInput == nil &&
		!r.localCofeed && len(r.directArms) == 0 && len(r.filters) == 0
}

// gradeDockTurn 职责：用两端的实际方向判断内部机排是否值得换端。
// 使用：坡道不能原地抬升时，先比较独占水平轨允许的出入方向。边界：无需改变端口、非同档或固定的轨道保持原位。
func (c conveyorConnection) gradeDockTurn() bool {
	a, b := c.source.head, c.target.head
	if a == nil || b == nil || c.source.inner == nil || c.target.inner == nil || a.a.z != 0 || b.a.z != 0 || a.record.ItemID != b.record.ItemID || a.record.ModelIndex != b.record.ModelIndex || c.from == nil && c.to == nil {
		return false
	}
	dx, dy := b.a.x-a.a.x, b.a.y-a.a.y
	s, t := c.source.outward(), c.target.outward()
	if s.x*dx+s.y*dy >= -conveyorMotionEpsilon && t.x*dx+t.y*dy <= conveyorMotionEpsilon {
		return false
	}
	c.chooseEndpoints()
	return a != c.route.start || b != c.route.end
}

// selectConveyorDocks 职责：解算已落位生产轨的可接入区间。使用：完成工厂刚性转向后，固定输入输出的实际接驳点再启动跨排寻路。边界：所有取放、特殊拓扑以及任何未证明独占的节点都保持不动。
// 逻辑流：1. 核对轨道独占性与固定点 => 2. 释放换端产生的无用尾段 => 3. 成对选择跨排接头并同步实物归属。
func (b *builder) selectConveyorDocks(ctx context.Context) {
	inside := b.directBoundaryUnits != nil
	if b.polarFrame != nil || b.setting.EnableFlowMonitor || b.setting.EnableIntermediateBuffer || len(b.machineRecycles) > 0 || b.cascadeTransport != nil {
		return
	}
	if inside {
		if !b.setting.DisableVerticalBelts || b.setting.StationInputPilerLevel > 1 || b.setting.UseMixed {
			return
		}
	} else if productionPackingOptions(ctx).ConveyorPlan < conveyorByLink {
		return
	}
	routes := b.transportRoutingRoutes()
	links := b.conveyorConnections(routes, false)
	b.prepareConveyorRails(links, inside)
	if inside {
		changed := false
		for _, c := range links {
			if c.gradeDockTurn() {
				changed = true
			}
		}
		// 方向改变后旧轨头、标注和最远取放点不再对应。必须重新证明才能收回任意端点。
		if changed {
			links = b.conveyorConnections(routes, false)
			b.prepareConveyorRails(links, true)
		}
	}
	fixed := map[*placed]bool{}
	for _, p := range b.all {
		if !surfaceIsBelt(p.record.ItemID) {
			if p.input != nil {
				fixed[p.input] = true
			}
			if p.output != nil {
				fixed[p.output] = true
			}
		}
	}
	b.preserveMode1Deliveries(fixed)
	preserveDenseCargoNeighborhoods(b.all, fixed)
	b.preserveDenseMaterialNetworkTracks(fixed)
	b.preserveDenseProducerSplits(fixed)
	removed := map[*placed]bool{}
	lines := map[*line]bool{}
	for _, c := range links {
		r := c.route
		// 分支过滤属于上游。独占证明仅覆盖下游输入时，可以释放其无负载尾端，保持整条过滤链和入口原位。
		if b.policy != nil && b.policy.density == densityDense && r.edge.FlowKind == "internal" && r.boundary == nil && r.cascade == nil && !r.localCofeed && len(r.directArms) == 0 && c.to.releaseInputTail(fixed, removed) {
			lines[c.to.row.line] = true
			if len(c.to.track) == 1 {
				c.target.inner = nil
			}
		}
		if c.source.head == nil || c.target.head == nil || !r.independentDockLink() || c.from == nil && c.to == nil {
			continue
		}
		var left, right [5]conveyorDock
		a := availableConveyorDocks(c.source, c.from, fixed, &left)
		d := availableConveyorDocks(c.target, c.to, fixed, &right)
		i, j := chooseConveyorDocks(a, d)
		if i > 0 {
			c.from.takeDock(i, removed)
			lines[r.from.line] = true
		}
		if j > 0 {
			c.to.takeDock(j, removed)
			lines[r.to.line] = true
		}
	}
	if len(removed) == 0 {
		return
	}
	keep := func(src []*placed) []*placed {
		dst := make([]*placed, 0, len(src))
		for _, p := range src {
			if !removed[p] {
				dst = append(dst, p)
			}
		}
		return dst
	}
	for l := range lines {
		l.all = keep(l.all)
	}
	b.all = keep(b.all)
}
