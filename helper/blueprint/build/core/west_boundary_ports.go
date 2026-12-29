package build

// 文件职责：在机器排落定后提取实际的接线端，一并选择整厂朝向与独立轨的进出端。
// 使用：组装生产单元之后、创建外部接口和全场路由之前。
// 边界：只有西侧直连可转厂，已有真实起终点的路线按两侧实际位置估价。所有正式占位和产能规则不变。

import (
	"DysonSphereBox/helper/blueprint/build/planning/conveyor"
	"context"
	"math"
)

// conveyorConnection 职责：将一条实际接线映射到两侧端口。使用：厂内和西侧候选共用。边界：未确认的内侧点或可逆轨保留空值。
type conveyorConnection struct {
	route          *transportRoute
	source, target westBoundaryHead
	// from、to 职责：分别保存来源轨和消费轨的独占证明。使用：中间工序择端。边界：与原始路线身份分开。
	from, to *westBoundaryRail
}

// conveyorConnections 职责：由真实 output 关系恢复带头内侧点。使用：方向决策与厂界落位。
// 边界：不从纯机臂推断来向，多条带汇入同一带头时不强选唯一前驱；只索引当前路线使用的端点。
func (b *builder) conveyorConnections(routes []*transportRoute, externalOnly bool) []conveyorConnection {
	links := make([]conveyorConnection, 0, len(routes))
	upstream := make(map[*placed]*placed)
	for _, r := range routes {
		if externalOnly && r.from != nil && r.to != nil {
			continue
		}
		src, dst := r.transportSource(), r.end
		link := conveyorConnection{route: r}
		if src != nil {
			link.source.head = src
			upstream[src] = nil
		}
		if dst != nil {
			link.target.head = dst
			if inner := dst.output; inner != nil && (surfaceIsBelt(inner.record.ItemID) || denseNativeBeltPort(inner.record.ItemID)) {
				link.target.inner = inner
			}
		}
		links = append(links, link)
	}
	if len(upstream) == 0 {
		return links
	}
	for _, p := range b.all {
		if p.output == nil || !surfaceIsBelt(p.record.ItemID) {
			continue
		}
		if old, ok := upstream[p.output]; ok {
			// 自身作为多入边哨兵；有效接头不可能以自身为上游。
			if old == nil {
				upstream[p.output] = p
			} else {
				upstream[p.output] = p.output
			}
		}
	}
	for i := range links {
		p := &links[i].source
		if p.head == nil {
			continue
		}
		if previous := upstream[p.head]; previous != nil {
			if previous != p.head {
				p.inner = previous
			}
		} else if p.head.input != nil && denseNativeBeltPort(p.head.input.record.ItemID) {
			p.inner = p.head.input
		}
	}
	return links
}

// port 职责：将真实接头投影为有向规划参数。使用：两端接线和厂界投影。边界：调用者已确认带头存在。
func (p westBoundaryHead) port() conveyor.Port {
	a, d := p.head.a, p.outward()
	return conveyor.Port{X: a.x, Y: a.y, Z: a.z, DX: d.x, DY: d.y}
}

// connectionCost 职责：以装箱时使用的同一有向连线度量比较已落位两端。使用：局部择向。边界：只估价，不提交预留。
func connectionCost(source, target westBoundaryHead) float64 {
	var estimate conveyor.Board
	return estimate.Score(conveyor.Link{Moving: source.port(), Fixed: target.port()}, 0, 0)
}

// chooseEndpoints 职责：比较两端各自可用的真实带头，最多四种组合。使用：跨机排直连。
// 边界：每个新端需重新留出一格接入，收益不足时保留原有位置。两端都固定时不做任何几何计算。
func (c conveyorConnection) chooseEndpoints() {
	if c.from == nil && c.to == nil {
		return
	}
	best := connectionCost(c.source, c.target)
	chosen := 0
	for mask := 1; mask < 4; mask++ {
		if mask&1 != 0 && c.from == nil || mask&2 != 0 && c.to == nil {
			continue
		}
		from, to := c.source, c.target
		allowance := 0.
		if mask&1 != 0 {
			from = c.from.opposite()
			allowance++
		}
		if mask&2 != 0 {
			to = c.to.opposite()
			allowance++
		}
		if v := connectionCost(from, to) + allowance; v < best-1e-6 {
			best, chosen = v, mask
		}
	}
	if chosen&1 != 0 {
		c.from.apply()
	}
	if chosen&2 != 0 {
		c.to.apply()
	}
}

// chooseWestBoundaryDirection 职责：比较已落位工厂的可行转向和接头。使用：全场接线之前。
// 边界：单排和没有纬带预算的候选只选择已有姿态下的带头；刚性旋转不改变局部机器槽与内线。
// 逻辑流：1. 按物理链筛选可逆轨 => 2. 已知起终点按相对位置择端 => 3. 外部接口按各可行朝向择端与厂界。
func (b *builder) chooseWestBoundaryDirection(ctx context.Context, rows []*transportRow, heightLimit float64) int {
	links := b.conveyorConnections(b.transportRoutingRoutes(), false)
	b.prepareWestBoundaryRails(links)
	// boundaryPort 职责：保存当前西侧外接口及其可用轨。使用：比较四向代价。边界：固定接口没有可换向轨。
	type boundaryPort struct {
		westBoundaryHead
		rail *westBoundaryRail
	}
	ports := make([]boundaryPort, 0, len(links))
	for _, link := range links {
		switch {
		case link.source.head != nil && link.target.head != nil:
			link.chooseEndpoints()
		case link.route.from == nil && link.target.head != nil:
			ports = append(ports, boundaryPort{link.target, link.to})
		case link.route.to == nil && link.source.head != nil:
			ports = append(ports, boundaryPort{link.source, link.from})
		}
	}
	if len(ports) == 0 {
		return 0
	}
	low, high := bounds(b.all)
	rotations := 1
	if len(rows) > 1 && !math.IsInf(heightLimit, 1) {
		rotations = 4
	}
	maxHeight := denseLatitudeHeightLimit(ctx, heightLimit)
	chosen, best := 0, math.Inf(1)
	for turn := 0; turn < rotations; turn++ {
		a, c := denseRotateVector(low, turn), denseRotateVector(high, turn)
		if turn > 0 && math.Abs(a.y-c.y)+1 > maxHeight {
			continue
		}
		left := min(a.x, c.x)
		cost := 0.
		for _, p := range ports {
			value := p.approachCost(turn, left)
			if p.rail != nil {
				value = min(value, p.rail.opposite().approachCost(turn, left))
			}
			cost += value
		}
		if cost < best-1e-6 {
			chosen, best = turn, cost
		}
	}
	for _, p := range ports {
		if p.rail != nil && p.rail.opposite().approachCost(chosen, 0) < p.approachCost(chosen, 0)-1e-6 {
			p.rail.apply()
		}
	}
	return chosen
}

// chooseFacilityConnections 职责：依照真实设施短带和机器轨联合选择接入方向。使用：箱塔布局落定。
// 边界：不变更箱臂、塔槽、设施内短带、合流或任何无独占证明的轨道，保留原有独立路线验收。
func (b *builder) chooseFacilityConnections() {
	if b.setting.EnableFlowMonitor || b.setting.EnableIntermediateBuffer || b.setting.StationInputPilerLevel > 1 {
		return
	}
	links := b.conveyorConnections(b.transportRoutingRoutes(), false)
	b.prepareWestBoundaryRails(links)
	for _, c := range links {
		if c.source.head != nil && c.target.head != nil && c.source.inner != nil && c.target.inner != nil &&
			c.source.head.a.z == 0 && c.target.head.a.z == 0 && c.source.head.record.ItemID == c.target.head.record.ItemID &&
			c.source.head.record.ModelIndex == c.target.head.record.ModelIndex && c.route.boundary != nil &&
			(c.route.from == nil) != (c.route.to == nil) {
			c.chooseEndpoints()
		}
	}
}
