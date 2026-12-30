package throughput

// 文件职责：从已验收的实体和精确量化需求构造单物料静态运输网络。
// 使用：在选定布局上检查分拣器及传送带的余量。边界：不读取分析器分流结果，不改变配方，不假定堆叠或额外科技。

import (
	"context"
	"math"
	"math/big"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
)

// Line 职责：关联工序和机器编号。使用：从成品绑定读取。边界：每台实际机器只计一次。
type Line struct {
	Production int
	Machines   []int
}

// Port 职责：保存已核对的真实外口。使用：每口独立给定流量。边界：外供和收货均不能任意重分配。
type Port struct {
	Index, Item int
	Supply      bool
	Rate        *big.Rat
}

// Change 职责：标识需要提升的单台设备。使用：在新快照应用并复核。边界：只提一级，不引入四级爪。
type Change struct {
	Index, Item int
	From, To    int16
}

// Estimate 职责：记录同时满足固定负荷的建议。使用：筛选候选和限制额外用料。边界：权重不是实际矿耗，未找到不代表不存在其他分流。
type Estimate struct {
	Changes       []Change
	Weight, Extra int
}

// site 职责：保存单物流设施的映射。使用：并查集合并同物料标签，进出节点独立承载带容量。边界：机器和塔的物料槽单列。
type site struct {
	parent, label, in, out int
	// origin 职责：将配送器和叠层机映射到宿主。使用：边和外口落点。边界：不跨工序合并库存。
	origin int
	// rail 职责：记录经分拣器转接前的独立连续带。使用：检查供料竞争。边界：分拣不把两段带合并成同一轨道。
	rail int
	// spare 职责：区分装机上限与计划需求。使用：检查能否超额抢料。边界：只标在生产机器上。
	spare bool
	// slots 职责：为每个有方向的物料独立分配节点。使用：机器或物流塔。边界：同物料回流不做推断。
	slots []slot
}

// slot 职责：隔离同设施的不同物料。使用：核查方向和过滤。边界：机器供给槽只允许流出。
type slot struct {
	item, node int
	supply     bool
}

// link 职责：临时保存有向实体连接。使用：确认物料后生成流量边。边界：arm 为负表示无独立设备的带间接续。
type link struct{ from, to, arm, item int }

// terminal 职责：固定一笔原料或产品的供需。使用：接到虚拟源或汇。边界：不改变真实端点。
type terminal struct {
	node   int
	supply bool
	rate   *big.Rat
}

// circuit 职责：组织单张图的编译期状态。使用：按固定顺序解析、建网、求流。边界：不修改记录和计划。
type circuit struct {
	// reserve 职责：记录仅因同带争用被否决时的等比例升档备选。使用：当前图的串行试算副本共享，所有常规分配失败后再取用。
	// 边界：只在允许升档且没有副产物排余时设置，不进入提交记录或外部缓存。
	reserve   *Estimate
	records   []blueprint.Building
	sites     []site
	links     []link
	terminals []terminal
	groups    []loadGroup
	flow      *network
	// scale 职责：把精确分数统一到整数单位。使用：仅在能无损表示时搜索。边界：溢出放弃本次优化。
	scale int64
	// prior 职责：保存合并、提速前的原分流能力。使用：按新图分拣器下标查找。边界：只影响竞争复核，不替代实物容量。
	prior map[int]*big.Rat
	// reporting 职责：仅成图说明可读取原版配方。使用：回流工艺重新核实毛流，普通仓罐只作收支平衡点。边界：不为调档建议放宽准入。
	reporting *loadReview
	// localStock 职责：按成品站点和物品登记同塔进出带。使用：外口拒绝及闭合检查。边界：无此类槽时不分配。
	localStock map[[2]int]uint8
}

// Evaluate 职责：寻找在给定利用率上限内可行的一组同位置升档。使用：输入必须已通过端口和计划核对。边界：不覆盖混带、增产、自循环和额外缓存设备。
func Evaluate(ctx context.Context, records []blueprint.Building, plan quant.Result, lines []Line, ports []Port, percent int) (Estimate, bool) {
	return evaluate(ctx, records, plan, lines, ports, percent, evaluationOptions{suggest: true})
}

// Transfer 职责：给出新图一处取料点所替代的原设备。使用：按相同跨度回算原分流量。边界：只接受原版一至二级的同类并联臂。
type Transfer struct {
	// Index 职责：新图上保留的分拣器序号。使用：查找带端点。边界：不得重复。
	Index int
	// From 职责：变更前的分拣器物品编号。使用：查询单臂额定能力。边界：不能代入新设备物品号。
	From int16
	// Count 职责：同一取料支路原台数。使用：单臂升档为一。边界：并联最多四台。
	Count int
}

// Fits 职责：核对给定实体在目标利用率下是否已存在全量运输分配。使用：分拣器合并或调档后独立重建流图。
// 边界：不给设备增加任何假想运力，失败只表示未证实，不能据此拒绝原图。
func Fits(ctx context.Context, records []blueprint.Building, plan quant.Result, lines []Line, ports []Port, percent int, before []Transfer) bool {
	_, ok := evaluate(ctx, records, plan, lines, ports, percent, evaluationOptions{before: before})
	return ok
}

// evaluate 职责：建立本次独立求流所需的真实节点。使用：建议时允许建增量弧，复核时只建实际弧。边界：不共享上次求解的残量。
func evaluate(ctx context.Context, records []blueprint.Building, plan quant.Result, lines []Line, ports []Port, percent int, options evaluationOptions) (Estimate, bool) {
	allowChanges, before := options.suggest, options.before
	n := len(records)
	if n == 0 || n > 50000 || ctx.Err() != nil || percent < 1 || percent > 100 || len(lines) == 0 || len(lines) != len(plan.Productions) {
		return Estimate{}, false
	}
	c := circuit{reporting: options.reporting, records: records, sites: make([]site, n), flow: newNetwork(n), links: make([]link, 0, n), scale: 1}
	if !c.inventory() || !c.machines(plan, lines) || !c.connect(ports) || ctx.Err() != nil {
		return Estimate{}, false
	}
	if len(before) > 0 && !c.bindTransfers(before, percent) {
		return Estimate{}, false
	}
	if c.reporting != nil {
		c.reporting.result.LocalStockSlots = len(c.localStock)
	}
	if trial := c.stockLoad(); trial != nil {
		if estimate, ok := trial.evaluate(ctx, percent, false); ok {
			c.describeSplit(trial)
			return estimate, true
		}
	}
	if !allowChanges || len(plan.Leftovers) != 0 {
		return c.evaluate(ctx, percent, allowChanges)
	}
	// 只收集候补，不干预原有分配选择和剪枝。限时耗尽时不可交付未完成的候补。
	c.reserve = new(Estimate)
	primary, ok := c.evaluate(ctx, percent, true)
	if ok || len(c.reserve.Changes) == 0 || ctx.Err() != nil {
		return primary, ok
	}
	return *c.reserve, true
}

// valid 职责：校验记录索引。使用：解引用前。边界：不接受空引用。
func (c *circuit) valid(i int) bool { return i >= 0 && i < len(c.records) }

// root 职责：查找物料标签所属连通分量。使用：带、仓、四向。边界：机器及塔按独立槽查找。
func (c *circuit) root(i int) int {
	if !c.valid(i) || c.sites[i].parent < 0 {
		return -1
	}
	for c.sites[i].parent != i {
		c.sites[i].parent = c.sites[c.sites[i].parent].parent
		i = c.sites[i].parent
	}
	return i
}

// tag 职责：给运输分量指定唯一物料。使用：标签可由带、过滤器、外口或工序给出。边界：冲突时跳过整张图。
func (c *circuit) tag(i, item int) bool {
	r := c.root(i)
	if r < 0 {
		return true
	}
	if item <= 0 || (c.sites[r].label != 0 && c.sites[r].label != item) {
		return false
	}
	c.sites[r].label = item
	return true
}

// join 职责：只合并物料身份。使用：相邻带或爪两端。边界：不连通反向流量。
func (c *circuit) join(x, y int) bool {
	a, b := c.root(x), c.root(y)
	if a < 0 || b < 0 || a == b {
		return true
	}
	if t := c.sites[a].label; t != 0 && !c.tag(b, t) {
		return false
	}
	c.sites[a].parent = b
	return true
}

// addSlot 职责：为机器或塔设置一种物料。使用：录入供需时分配。边界：回流配方的输入、输出必须方向不同，其余重复槽拒绝。
func (c *circuit) addSlot(i, it int, supply bool) int {
	for _, s := range c.sites[i].slots {
		if s.item == it && !(c.reporting != nil && s.supply != supply && c.valid(i) && recycleRecipe(int(c.records[i].RecipeID))) {
			return -1
		}
	}
	v := c.flow.node()
	c.sites[i].slots = append(c.sites[i].slots, slot{it, v, supply})
	return v
}

// machines 职责：按每台机器等负荷、叠层按层数分摊工序的计划毛流。使用：仅验证这一种实际可行分配。边界：总产量、总投料与原量化完全一致。
func (c *circuit) machines(plan quant.Result, lines []Line) bool {
	seen := make([]bool, len(lines))
	height := make([]int, len(c.records))
	owners := make([]int, len(c.records))
	for _, l := range lines {
		if l.Production < 0 || l.Production >= len(lines) || seen[l.Production] {
			return false
		}
		seen[l.Production] = true
		p := plan.Productions[l.Production]
		if p.IncreasePoints != 0 || p.ProliferatorMode != 0 || (c.reporting == nil && recycleRecipe(p.RecipeID)) || p.MachineCount < 1 || len(l.Machines) != p.MachineCount {
			return false
		}
		for _, i := range l.Machines {
			if !c.valid(i) || owners[i] != 0 {
				return false
			}
			b := c.records[i]
			if int(b.ItemID) != p.MachineID || int(b.RecipeID) != p.RecipeID || p.RecipeID <= 0 {
				return false
			}
			root := i
			for h := 1; b.ItemID == 2901 || b.ItemID == 2902; h++ {
				down := int(c.records[root].InputObjIdx)
				if !c.valid(down) || c.records[down].ItemID != b.ItemID {
					break
				}
				if h >= 15 {
					return false
				}
				root = down
			}
			c.sites[i].origin = root
			height[root]++
			owners[i] = l.Production + 1
		}
		for _, i := range l.Machines {
			if owners[c.sites[i].origin] != l.Production+1 {
				return false
			}
		}
		load, err := quant.ParseExactNumberInput(p.ExactMachineCountExact, p.ExactMachineCount)
		if err != nil || load.Sign() <= 0 {
			return false
		}
		margin := new(big.Rat).Quo(big.NewRat(int64(p.MachineCount), 1), load)
		if margin.Cmp(big.NewRat(1, 1)) < 0 {
			return false
		}
		if margin.Cmp(big.NewRat(1, 1)) > 0 {
			for _, i := range l.Machines {
				c.sites[i].spare = true
			}
		}
		groups := [2][]quant.ItemRate{p.Inputs, p.Outputs}
		recycle := recycleRecipe(p.RecipeID)
		if recycle {
			// 回流净额抹去了内部搬运量。重验原版配方、台数、满载毛流和净额，不从外口差额猜测。
			facts, err := quant.ValidatedProductionFacts(c.reporting.dataset, p)
			if err != nil || !facts.StrictExact || facts.Capacity == nil {
				return false
			}
			groups = [2][]quant.ItemRate{facts.Capacity.GrossInputs, facts.Capacity.GrossOutputs}
		}
		for d, items := range groups {
			for _, item := range items {
				total, err := quant.ItemRateExact(item)
				if err != nil || total.Sign() <= 0 || item.ItemID <= 0 {
					return false
				}
				if recycle {
					// 毛流按配置满载提供。以精确机器数还原本次目标，料仓与机器输入输出不可相互抵消。
					total = new(big.Rat).Quo(total, margin)
				}
				first := len(c.terminals)
				unit := new(big.Rat).Quo(total, big.NewRat(int64(p.MachineCount), 1))
				for _, i := range l.Machines {
					if height[i] == 0 {
						continue
					}
					rate := unit
					if height[i] > 1 {
						rate = new(big.Rat).Mul(unit, big.NewRat(int64(height[i]), 1))
					}
					v := c.addSlot(i, item.ItemID, d == 1)
					if v < 0 {
						return false
					}
					c.terminals = append(c.terminals, terminal{v, d == 1, rate})
				}
				if len(c.terminals) > first+1 && margin.Cmp(big.NewRat(1, 1)) > 0 {
					c.groups = append(c.groups, loadGroup{first: first, end: len(c.terminals), line: l.Production, total: total, margin: margin})
				}
			}
		}
	}
	for i, b := range c.records {
		if b.RecipeID > 0 && owners[i] == 0 {
			return false
		}
	}
	return true
}

// inventory 职责：按记录建带、分流器、配送仓和塔槽。使用：只为同类同物料设置虚拟转运。边界：不证明无人机、飞船、供电或库存够用。
func (c *circuit) inventory() bool {
	for i, b := range c.records {
		if int(b.Index) != i {
			return false
		}
		s := &c.sites[i]
		s.parent = -1
		s.origin = i
		switch {
		case belt(b.ItemID) || b.ItemID == 2020 || b.ItemID == 2101 || c.reporting != nil && b.ItemID == 2106:
			if b.ItemID == 2106 && (len(b.Parameters) < 2 || b.Parameters[0] != 1 || b.Parameters[1] != 1) {
				return false
			}
			s.parent = i
			s.in = c.flow.node()
			s.out = s.in
			if belt(b.ItemID) {
				s.out = c.flow.node()
				if len(b.Parameters) > 0 && b.Parameters[0] > 0 {
					s.label = int(b.Parameters[0])
				}
			}
		case c.reporting != nil && b.ItemID == 2030 && b.InputObjIdx < 0 && b.OutputObjIdx < 0:
		// 不接入实物流的流速监测器不提供任何物料。
		case arm(b.ItemID), station(b.ItemID), b.ItemID == 2107, b.ItemID == 2201, b.RecipeID > 0:
		default:
			return false
		}
	}
	hubs := map[[2]int]int{}
	for i, b := range c.records {
		if b.ItemID == 2107 {
			j := int(b.InputObjIdx)
			if !c.valid(j) || c.records[j].ItemID != 2101 || len(b.Parameters) < 2 || !c.tag(j, int(b.FilterID)) {
				return false
			}
			c.sites[i].origin = j
			if !c.depot(j, int(b.FilterID), b.Parameters[1], hubs) {
				return false
			}
		} else if station(b.ItemID) {
			if len(b.Parameters) < 329 {
				return false
			}
			for k := 0; k < stationSlots(b.ItemID); k++ {
				it, role := int(b.Parameters[6*k]), b.Parameters[6*k+1]
				if c.reporting != nil && role == 0 && LocalStockSlot(&b, it) != 0 && !c.addLocalStock(i, it) {
					return false
				}
				if it > 0 && role > 0 && !c.depot(i, it, role, hubs) {
					return false
				}
			}
		}
	}
	for i, b := range c.records {
		if b.ItemID == 2101 && len(c.sites[i].slots) != 1 && !(c.reporting != nil && len(c.sites[i].slots) == 0) {
			return false
		}
	}
	return true
}

// depot 职责：连接同物料库存供需。使用：同类设施通过公共节点线性建边。边界：塔仓不与配送仓直接交换。
func (c *circuit) depot(i, it int, role int32, hubs map[[2]int]int) bool {
	if it <= 0 || (role != 1 && role != 2) {
		return false
	}
	s := &c.sites[i]
	key := [2]int{it, 0}
	v := s.in
	if c.records[i].ItemID == 2101 {
		if len(s.slots) > 0 {
			return false
		}
		s.slots = []slot{{it, v, role == 1}}
	} else {
		key[1] = 1
		v = c.addSlot(i, it, role == 1)
		if v < 0 {
			return false
		}
	}
	h, ok := hubs[key]
	if !ok {
		h = c.flow.node()
		hubs[key] = h
	}
	if role == 1 {
		c.flow.add(v, h, math.MaxInt64, 0)
	} else {
		c.flow.add(h, v, math.MaxInt64, 0)
	}
	return true
}
