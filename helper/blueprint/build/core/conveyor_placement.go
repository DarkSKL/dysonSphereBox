package build

// 文件职责：把独立机排、共享供料、跨排接驳及实体厂界统一为一份有方向的接线图。
// 使用：装箱前绑定实际带头，每次旋转刷新切向，接线图随落位逐条闭合。
// 边界：不移动分拣器落点，不改物流配额，所有实际碰撞和线路仍独立求解。

import (
	"math"

	"DysonSphereBox/helper/blueprint/build/planning/conveyor"
)

// conveyorPlacement 职责：只保存本候选内部的接线事实与已排布线段；使用：整数轮廓、细移及压缩择位；边界：从不写回共享配方图。
type conveyorPlacement struct {
	// board 记录已经落位的通道，在试摆中作为软约束。
	board conveyor.Board
	// inner 和 previous 分别记录带头对应的内侧节点、唯一实物前驱。
	inner    map[*placed]*placed
	previous map[*placed]*placed
	// ranks 仅在从交付端逆推时参与同分排序。
	ranks []int
	// links 与 ports 只属于当前姿态，boundary 和 west 则代表已落位的厂界约束。
	links    []conveyor.Link
	ports    []vector
	boundary []vector
	west     float64
}

// newConveyorPlacement 职责：按实际输出连接建立唯一前驱索引；使用：已有轨道可能没有反向引用；边界：多源汇入不假定其中一条是唯一来向。
func newConveyorPlacement(all []*placed, n int) *conveyorPlacement {
	c := &conveyorPlacement{inner: map[*placed]*placed{}, previous: map[*placed]*placed{}, ranks: make([]int, n)}
	for _, p := range all {
		if p.output == nil || !surfaceIsBelt(p.record.ItemID) || !surfaceIsBelt(p.output.record.ItemID) {
			continue
		}
		if _, exists := c.previous[p.output]; exists {
			c.previous[p.output] = nil
		} else {
			c.previous[p.output] = p
		}
	}
	return c
}

// bind 职责：绑定一个真实带头；使用：下游端利用向内的输出，供料端利用唯一上游；边界：禁止将其他可动单元中的线段当成本单元方向。
func (c *conveyorPlacement) bind(head *placed, source bool, owners map[*placed]int) *placed {
	p := head.output
	if source {
		p = head.input
		if previous, ok := c.previous[head]; ok {
			p = previous
		}
	}
	if p != nil {
		i, ok := owners[p]
		if !ok || i != owners[head] || !surfaceIsBelt(p.record.ItemID) && !denseNativeBeltPort(p.record.ItemID) {
			p = nil
		}
	}
	if old, ok := c.inner[head]; ok && old != p {
		p = nil
	}
	c.inner[head] = p
	return p
}

// port 职责：按当前朝向生成工作格带头及朝外切线；使用：每个姿态只算一次；边界：内侧点不明确时为零方向。
func (c *conveyorPlacement) port(p *placed) conveyor.Port {
	v := westBoundaryHead{head: p, inner: c.inner[p]}.outward()
	return conveyor.Port{X: p.a.x, Y: p.a.y, Z: p.a.z, DX: v.x, DY: v.y}
}

// prepare 职责：把已闭合的接线与西侧占用投影到当前姿态；使用：每次旋转后、遍历平移位置之前调用；边界：同一试放过程不改已确定的线路。
func (c *conveyorPlacement) prepare(wires []denseSpatialWire, ports []productionPlacementPort) {
	c.links = c.links[:0]
	for _, wire := range wires {
		c.links = append(c.links, conveyor.Link{Moving: c.port(wire.moving), Fixed: c.port(wire.fixed), Weight: wire.weight})
	}
	c.ports = c.ports[:0]
	for _, port := range ports {
		v := port.head.a
		v.x = westBoundaryHead{head: port.head, inner: port.inner}.approachCost(0, 0)
		c.ports = append(c.ports, v)
	}
}

// commit 职责：把新闭合的工序通道和外口投影写入本候选；使用：落位之后调用；边界：投影仅用于后续评分。
func (c *conveyorPlacement) commit(wires []denseSpatialWire, ports []productionPlacementPort) {
	c.prepare(wires, ports)
	for _, link := range c.links {
		c.board.Reserve(link)
	}
	c.boundary = append(c.boundary, c.ports...)
}

// score 职责：同时计算工序之间和单元至厂界的估测走带代价；使用：枚举合法轮廓与微调；边界：向西扩张也要计入此前外口被迫延长的距离。
func (c *conveyorPlacement) score(dx, dy, west float64) float64 {
	d := 0.
	for _, link := range c.links {
		d += c.board.Score(link, dx, dy)
	}
	for _, port := range c.ports {
		d += port.x + dx - west
		for _, other := range c.boundary {
			d += max(0, 1-math.Abs(port.y+dy-other.y))
		}
	}
	// 已落位带头的横坐标相同，只有西边界会随本次占位变化。
	return d + float64(len(c.boundary))*(c.west-west)
}

// prepareWireCosts 职责：冻结当前朝向的接线参数；使用：四向轮廓遍历；边界：未启用走廊的候选走已有距离估计。
func (p *productionPlacement) prepareWireCosts(number int, wires []denseSpatialWire) {
	if p != nil && p.network != nil {
		p.network.prepare(wires, p.boundary[number])
	}
}

// wiringCost 职责：为同一位置返回唯一的走线估计；使用：粗排和微调共用；边界：面积与长宽比由上层统一计算。
func (p *productionPlacement) wiringCost(wires []denseSpatialWire, dx, dy, west float64) float64 {
	if p != nil && p.network != nil {
		return p.network.score(dx, dy, west)
	}
	return denseSpatialWireCost(wires, dx, dy)
}

// prepareTranslation 职责：移动一个单元时重新构造其余单元的已连通通道。使用：按当前绝对姿态刷新邻端和厂界，完整继承初排的方向成本。边界：以归属序号只登记一次固定连接，移动单元全部撤出后再试探。
func (p *productionPlacement) prepareTranslation(number int, west float64, owners map[*placed]int, wires []denseSpatialWire) {
	c := p.network
	c.board.Reset()
	c.west = west
	c.boundary = c.boundary[:0]
	for i, group := range p.wires {
		if i == number {
			continue
		}
		for _, w := range group {
			if j := owners[w.fixed]; j < i && j != number {
				c.board.Reserve(conveyor.Link{Moving: c.port(w.moving), Fixed: c.port(w.fixed)})
			}
		}
		for _, v := range p.boundary[i] {
			c.boundary = append(c.boundary, v.head.a)
		}
	}
	c.prepare(wires, p.boundary[number])
}
