package throughput

// 文件职责：按配置满负荷的确定上界，为整种物料和单机专用臂选择较低档位。
// 使用：仅用于用户主动请求的省料试算。边界：保留外部接口、生产设备和拓扑，不能依靠分支恰好均分或半负荷运转节省材料。

import (
	"context"
	"math/big"
	"slices"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
)

// materialDemand 职责：汇总一种物料的两个全速边界。使用：所有入料端和产物端分别求和，取大值。
// 边界：混合速度的原有运输带不降档。
type materialDemand struct {
	// total 职责：区分供给与消耗。使用：叠加全速机器及原计划外口。边界：不抵减副产物。
	total [2]big.Rat
	// branches 职责：统计同物料参与供给和取用的独立工序及外口。使用：保护多个端点争用的取料份额。边界：同一工序的平行机器只算一次。
	branches [2]int
	// beltID 职责：记录该物料的统一带型。使用：检查是否整网同档。边界：负值代表档位混用。
	beltID int16
}

// machineStream 职责：区别同工序每类物料和流入流出方向。使用：按工序汇总专用分拣器割集。边界：不将平行机组的负荷固定为平均值。
type machineStream struct {
	// line、item 职责：标识工序和物料。使用：查找额定毛量。边界：工序编号从零开始。
	line, item int
	// supply 职责：区分从机器输出和被机器消耗。使用：按端点选取配方侧。边界：不表达外供方向。
	supply bool
}

// streamCapacity 职责：关联工序的计划速率、单台满负荷速率和全部分拣器的运力。
// 使用：前者除以总能力，得到任意方案都必须达到的峰值下界。边界：只有单机专用臂使用单机上界。
type streamCapacity struct {
	// required、perUnit 职责：记录量化需求与单机额定上界。使用：精确有理数比较。边界：不得修改量化结果。
	required, perUnit *big.Rat
	// capacity 职责：累加全部实际分拣器名义能力。使用：只统计跨越该配方端口的设备。边界：一个方向最多统计一次。
	capacity big.Rat
}

// materialBounds 职责：从具体产品、物料和堆叠关系计算安全下界。使用：直接引用经拓扑确认的机器和转运。
// 边界：工序毛量、端口或有向流未知时直接停止省料。
type materialBounds struct {
	// materials 职责：按物料查找整厂的上下游界。使用：决定整组带可用档位。边界：不能按局部流量抹去其余支路。
	materials map[int]*materialDemand
	// streams 职责：维护机器口的割集。使用：每一物料按工序和方向建立一个表项。边界：不合并不同工序。
	streams map[machineStream]*streamCapacity
	// owner、height 职责：由机器根索引找到工序和堆叠数。使用：计算机臂最大负荷。边界：非机器无堆叠。
	owner, height []int
	// floor 职责：不可避免的最低峰值。使用：限制降档后的最高负载。边界：始终不超过配置利用率上限。
	floor big.Rat
}

// add 职责：把毛量记入物料的相应方向。使用：端口和工序的全速需求。边界：量化校验已保证速率为正。
func (m *materialBounds) add(item int, supply bool, x *big.Rat) {
	v := m.materials[item]
	if v == nil {
		v = new(materialDemand)
		m.materials[item] = v
	}
	k := 0
	if supply {
		k = 1
	}
	v.total[k].Add(&v.total[k], x)
	v.branches[k]++
}

// require 职责：用必经端点或工序割集更新最低峰值。使用：需求除以不可绕过的额定能力。边界：不向上舍入。
func (m *materialBounds) require(rate, cap *big.Rat) bool {
	if cap == nil || cap.Sign() <= 0 {
		return false
	}
	var r big.Rat
	if r.Quo(rate, cap).Cmp(&m.floor) > 0 {
		m.floor.Set(&r)
	}
	return true
}

// ratesByItem 职责：汇总同一侧的无损速率。使用：核对配置毛流不小于计划。边界：不接受缺失、无效或非正速率。
func ratesByItem(rows []quant.ItemRate) map[int]*big.Rat {
	sums := make(map[int]*big.Rat, len(rows))
	for _, v := range rows {
		q, err := quant.ItemRateExact(v)
		if err != nil || q.Sign() <= 0 || v.ItemID <= 0 {
			return nil
		}
		if sums[v.ItemID] == nil {
			sums[v.ItemID] = new(big.Rat)
		}
		sums[v.ItemID].Add(sums[v.ItemID], q)
	}
	return sums
}

// fullRates 职责：按工序和真实塔高恢复每项毛量。使用：先核实配置满负荷口径，再建立整种物料的上界。边界：不推定未提供的产能。
func (c *circuit) fullRates(plan quant.Result, lines []Line, ports []Port) *materialBounds {
	m := &materialBounds{materials: map[int]*materialDemand{}, streams: map[machineStream]*streamCapacity{}, owner: make([]int, len(c.records)), height: make([]int, len(c.records))}
	for _, line := range lines {
		p := plan.Productions[line.Production]
		if p.Capacity == nil || p.Capacity.Basis != "configured-full-load" {
			return nil
		}
		for _, i := range line.Machines {
			origin := c.sites[i].origin
			m.owner[origin] = line.Production
			m.height[origin]++
		}
		for side, expected := range [][]quant.ItemRate{p.Inputs, p.Outputs} {
			gross := p.Capacity.GrossInputs
			if side == 1 {
				gross = p.Capacity.GrossOutputs
			}
			full, req := ratesByItem(gross), ratesByItem(expected)
			if req == nil || full == nil || len(req) != len(full) {
				return nil
			}
			for item, r := range req {
				x := full[item]
				if x == nil || x.Cmp(r) < 0 {
					return nil
				}
				m.add(item, side == 1, x)
				m.streams[machineStream{line.Production, item, side == 1}] = &streamCapacity{required: r, perUnit: new(big.Rat).Quo(x, big.NewRat(int64(p.MachineCount), 1))}
			}
		}
	}
	for _, p := range ports {
		m.add(p.Item, p.Supply, p.Rate)
		if b := c.records[p.Index]; belt(b.ItemID) && !m.require(p.Rate, capacity(b.ItemID, 0, big.NewRat(1, 1))) {
			return nil
		}
	}
	return m
}

// acyclicRoutes 职责：核实在两次生产动作之间，货物不可能重复绕经同一带段。使用：在独立的试算流图中补上所有实物弧再做拓扑排序。
// 边界：不跨机器连通输入和输出。仅处理还没有进入残量求解的临时图，不把有向环视作额外供给。
func (g *network) acyclicRoutes(devices []device) bool {
	for _, d := range devices {
		g.add(d.from, d.to, 1, 0)
	}
	in := make([]int, len(g.head))
	for i := 0; i < len(g.edges); i += 2 {
		in[g.edges[i].to]++
	}
	queue := make([]int, 0, len(in))
	for k, n := range in {
		if n == 0 {
			queue = append(queue, k)
		}
	}
	for j := 0; j < len(queue); j++ {
		for i := g.head[queue[j]]; i >= 0; i = g.edges[i].next {
			if i&1 == 1 {
				continue
			}
			n := g.edges[i].to
			in[n]--
			if in[n] == 0 {
				queue = append(queue, n)
			}
		}
	}
	return len(queue) == len(in)
}

// machineEndpoint 职责：识别分拣器两端机器。使用：只将一端是机器且另一端是传送带的连接列为省料候选。边界：直连机器及中继仍参与割集统计。
func machineEndpoint(e link, supply bool) (machine, other int) {
	machine, other = e.to, e.from
	if supply {
		machine, other = other, machine
	}
	return machine, other
}

// bounds 职责：核算全厂不可避免的峰值与各带型。使用：仅从物品标签和实际连接推算。边界：未知端点或无额定能力时关闭省料。
func (c *circuit) bounds(m *materialBounds, devices []device, percent int, fixed map[int]int) bool {
	for _, d := range devices {
		item, locked := fixed[d.index]
		if locked && item != d.item {
			return false
		}
		b := c.records[d.index]
		if !belt(b.ItemID) {
			continue
		}
		v := m.materials[d.item]
		if v == nil || v.total[0].Sign() <= 0 || v.total[1].Sign() <= 0 {
			return false
		}
		if locked {
			v.beltID = -1
		} else if v.beltID == 0 {
			v.beltID = b.ItemID
		} else if v.beltID != b.ItemID {
			v.beltID = -1
		}
	}
	one := big.NewRat(1, 1)
	for _, e := range c.links {
		if e.arm < 0 {
			continue
		}
		b := c.records[e.arm]
		limit := capacity(b.ItemID, int(b.Parameters[0]), one)
		if limit == nil {
			return false
		}
		for _, supply := range []bool{false, true} {
			k, _ := machineEndpoint(e, supply)
			if m.height[k] == 0 {
				continue
			}
			row := m.streams[machineStream{m.owner[k], e.item, supply}]
			if row == nil {
				return false
			}
			row.capacity.Add(&row.capacity, limit)
		}
	}
	for _, row := range m.streams {
		if !m.require(row.required, &row.capacity) {
			return false
		}
	}
	if maxLoad := big.NewRat(int64(percent), 100); m.floor.Cmp(maxLoad) > 0 {
		m.floor.Set(maxLoad)
	}
	return m.floor.Sign() > 0
}

// cheaper 职责：选择满足单件上界的最低同类原型。使用：逐档精确比较。边界：同档、四级分拣器和容量刚好压线均不变。
func (m *materialBounds) cheaper(id int16, span int, upper *big.Rat) int16 {
	first := int16(2001)
	if arm(id) {
		first = 2011
	}
	if id == 2014 {
		return id
	}
	for i := first; i < id; i++ {
		if cap := capacity(i, span, &m.floor); cap != nil && upper.Cmp(cap) < 0 {
			return i
		}
	}
	return id
}

// conservationPlan 职责：按同种物料统一降带，按单机满载上界核算机器臂。使用：变化列表只包含确实节省的设备。
// 边界：不动有多个来源或去向的物料、已升档的记录、转接臂、四级臂和未确认的设备。
func (c *circuit) conservationPlan(m *materialBounds, devices []device, fixed map[int]int) []Change {
	var edits []Change
	levels := map[int]int16{}
	for _, d := range devices {
		b := c.records[d.index]
		if fixed[d.index] != 0 || !belt(b.ItemID) || b.ItemID == 2001 {
			continue
		}
		v := m.materials[d.item]
		if v.beltID != b.ItemID || v.branches != [2]int{1, 1} {
			continue
		}
		level := levels[d.item]
		if level == 0 {
			bound := &v.total[0]
			if v.total[1].Cmp(bound) > 0 {
				bound = &v.total[1]
			}
			level = m.cheaper(b.ItemID, 0, bound)
			levels[d.item] = level
		}
		if level != b.ItemID {
			edits = append(edits, Change{d.index, d.item, b.ItemID, level})
		}
	}
	for _, e := range c.links {
		if e.arm < 0 || fixed[e.arm] != 0 {
			continue
		}
		// 一条公共带可以满足总量，但各工序对同一批货物的取料优先次序受臂速影响。
		// 同种物料有多个来源或目的地时保留所有专机臂，包括向公共带上料的生产端。
		if v := m.materials[e.item]; v == nil || v.branches != [2]int{1, 1} {
			continue
		}
		b := c.records[e.arm]
		if b.ItemID != 2012 && b.ItemID != 2013 {
			continue
		}
		for _, supply := range []bool{false, true} {
			k, other := machineEndpoint(e, supply)
			if m.height[k] == 0 || !belt(c.records[other].ItemID) {
				continue
			}
			r := m.streams[machineStream{m.owner[k], e.item, supply}]
			var bound big.Rat
			bound.Mul(r.perUnit, big.NewRat(int64(m.height[k]), 1))
			if level := m.cheaper(b.ItemID, int(b.Parameters[0]), &bound); level != b.ItemID {
				edits = append(edits, Change{e.arm, e.item, b.ItemID, level})
			}
		}
	}
	return edits
}

// Conserve 职责：仅在整图存在可证明的保守降档方案时返回省料列表。使用：已批准的输入及单独验收的局部升档建议。
// 边界：不对未覆盖的拓扑或满载口径推测运力。重新构建图并核对真实容量，超时或无解均放弃。
func Conserve(ctx context.Context, records []blueprint.Building, plan quant.Result, lines []Line, ports []Port, percent int, upgrades []Change) []Change {
	if len(records) == 0 || len(records) > 50000 || ctx.Err() != nil || percent <= 0 || percent > 100 || len(lines) == 0 || len(lines) != len(plan.Productions) {
		return nil
	}
	working := slices.Clone(records)
	fixed := make(map[int]int, len(upgrades))
	var prior []Transfer
	for _, v := range upgrades {
		if v.Index < 0 || v.Index >= len(working) || v.Item <= 0 || fixed[v.Index] != 0 || working[v.Index].ItemID != v.From || v.To != v.From+1 {
			return nil
		}
		if v.From != 2001 && v.From != 2002 && v.From != 2011 && v.From != 2012 {
			return nil
		}
		fixed[v.Index] = v.Item
		working[v.Index].ItemID = v.To
	}
	c := circuit{records: working, sites: make([]site, len(working)), flow: newNetwork(len(working)), scale: 1, links: make([]link, 0, len(working))}
	if !c.inventory() || !c.machines(plan, lines) || !c.connect(ports) || ctx.Err() != nil {
		return nil
	}
	for _, v := range upgrades {
		r := working[v.Index]
		if arm(v.From) && belt(working[r.InputObjIdx].ItemID) && belt(working[r.OutputObjIdx].ItemID) {
			prior = append(prior, Transfer{v.Index, v.From, 1})
		}
	}
	m := c.fullRates(plan, lines, ports)
	if m == nil {
		return nil
	}
	devices, ok := c.devices(100, false)
	if !ok || !c.flow.acyclicRoutes(devices) || !c.bounds(m, devices, percent, fixed) || ctx.Err() != nil {
		return nil
	}
	changes := c.conservationPlan(m, devices, fixed)
	if len(changes) == 0 || ctx.Err() != nil {
		return nil
	}
	for _, v := range changes {
		working[v.Index].ItemID = v.To
	}
	if !Fits(ctx, working, plan, lines, ports, percent, prior) || ctx.Err() != nil {
		return nil
	}
	return changes
}
