package throughput

// 文件职责：把真实带爪的额定能力与工序速率换算到相同的无损整数单位。
// 使用：按蓝图实际记录拆点限流。边界：倍率不可表示或没有可行流时不返回建议。

import (
	"context"
	"math"
	"math/big"

	"DysonSphereBox/helper/transport"
)

// device 职责：把实体与原有容量、增量容量的两条弧对应。使用：求流完成后按实际占用提档。边界：不降级，也不修改跨度。
type device struct {
	index, item, from, to int
	base, next            *big.Rat
	arc                   int
}

// include 职责：扩展当前分母最小公倍数。使用：写入残量图之前。边界：超出整数范围立即跳过，不用浮点近似。
func (c *circuit) include(r *big.Rat) bool {
	if r == nil || r.Sign() <= 0 || !r.Num().IsInt64() || !r.Denom().IsInt64() {
		return false
	}
	a, b := c.scale, r.Denom().Int64()
	for b != 0 {
		a, b = b, a%b
	}
	unit := r.Denom().Int64() / a
	if math.MaxInt64/unit < c.scale {
		return false
	}
	c.scale *= unit
	return true
}

// units 职责：写入共同整数单位。使用：所有分数已调用 include 后。边界：零值代表无法无损转换。
func (c *circuit) units(r *big.Rat) int64 {
	k := c.scale / r.Denom().Int64()
	if math.MaxInt64/k < r.Num().Int64() {
		return 0
	}
	return k * r.Num().Int64()
}

// capacity 职责：复用项目唯一的带爪额定容量表。使用：计算预留余量后的上界。边界：不假定增益、堆叠或额外科技。
func capacity(id int16, span int, ratio *big.Rat) *big.Rat {
	var v *big.Rat
	var err error
	if belt(id) {
		v, err = transport.BeltCapacityRat(int(id - 2000))
	} else {
		v, err = transport.InserterCapacityRat(int(id-2010), span)
	}
	if err != nil {
		return nil
	}
	return new(big.Rat).Mul(v, ratio)
}

// weight 职责：提供型号的相对用料权重。使用：比较同一张图的带爪增幅。边界：不换算成矿物总量或能耗。
func weight(id int16) int {
	if belt(id) {
		return [...]int{1, 2, 4}[id-2001]
	}
	return [...]int{1, 2, 3, 6}[id-2011]
}

// devices 职责：还原单段带入流和物理爪的共享上限。使用：每个型号、跨度只查一次能力。边界：带间接续本身不额外增加容量。
func (c *circuit) devices(percent int, allowChanges bool) ([]device, bool) {
	ratio := big.NewRat(int64(percent), 100)
	cache := [15][4]*big.Rat{}
	get := func(id int16, span int) *big.Rat {
		v := &cache[id-2000][span]
		if *v == nil {
			r := capacity(id, span, ratio)
			if !c.include(r) {
				return nil
			}
			*v = r
		}
		return *v
	}
	list := make([]device, 0, len(c.records))
	for i, b := range c.records {
		if !belt(b.ItemID) {
			continue
		}
		s := c.sites[i]
		it := c.sites[c.root(i)].label
		if it == 0 {
			return nil, false
		}
		list = append(list, device{index: i, item: it, from: s.in, to: s.out})
	}
	for _, e := range c.links {
		a, b := c.endpoint(e.from, e.item, true), c.endpoint(e.to, e.item, false)
		if e.arm < 0 {
			c.flow.add(a, b, math.MaxInt64, 0)
			continue
		}
		list = append(list, device{index: e.arm, item: e.item, from: a, to: b})
	}
	for k := range list {
		d := &list[k]
		b := c.records[d.index]
		span := 0
		if arm(b.ItemID) {
			span = int(b.Parameters[0])
		}
		d.base = get(b.ItemID, span)
		if d.base == nil {
			return nil, false
		}
		if allowChanges && (b.ItemID < 2003 || b.ItemID == 2011 || b.ItemID == 2012) {
			d.next = get(b.ItemID+1, span)
			if d.next == nil {
				return nil, false
			}
		}
	}
	return list, true
}

// evaluate 职责：先核对原图，再只记录确实超过原容量保留线的设备。使用：图和外口完整时。边界：缺少任一端点的完整流就放弃整个改造。
func (c *circuit) evaluate(ctx context.Context, percent int, allowChanges bool) (Estimate, bool) {
	list, ok := c.devices(percent, allowChanges)
	if !ok {
		return Estimate{}, false
	}
	if len(c.groups) > 0 {
		return c.flexible(ctx, list, allowChanges)
	}
	return c.direct(ctx, list, true)
}

// direct 职责：固定所有机器的负荷后求流。使用：原负荷和备选负荷。边界：不能单独放宽某一种配方需求。
func (c *circuit) direct(ctx context.Context, list []device, protect bool) (Estimate, bool) {
	for _, t := range c.terminals {
		if !c.include(t.rate) {
			return Estimate{}, false
		}
	}
	g := c.flow
	for _, t := range c.terminals {
		n := c.units(t.rate)
		if n <= 0 {
			return Estimate{}, false
		}
		if t.supply {
			g.add(g.source, t.node, n, 0)
		} else {
			g.add(t.node, g.sink, n, 0)
		}
	}
	result, ok := c.run(ctx, list)
	if protect && ok && (len(result.Changes) > 0 || len(c.prior) > 0) && c.shareRisk(list, result) {
		return Estimate{}, false
	}
	return result, ok
}

// run 职责：汇总设备实际流量与升档权重。使用：负荷和容量已统一为整数。边界：不在求解过程中修改真实设备。
func (c *circuit) run(ctx context.Context, list []device) (Estimate, bool) {
	g := c.flow
	var result Estimate
	for i := range list {
		d := &list[i]
		n := c.units(d.base)
		if n <= 0 {
			return Estimate{}, false
		}
		result.Weight += weight(c.records[d.index].ItemID)
		d.arc = g.add(d.from, d.to, n, 0)
		if d.next != nil {
			extra := c.units(d.next) - n
			if extra <= 0 {
				return Estimate{}, false
			}
			g.add(d.from, d.to, extra, 1)
		}
	}
	// 大型工厂常有数千条不同深度的独立取料或出货支线。按树的守恒式一次消元，避免为每层重复扫描整网。
	// 仅在成品报告的大图上摊销额外工作区。通用求流仍负责有环网络和升降档建议。
	if c.reporting != nil && len(c.records) >= 16384 {
		if feasible, decided := g.branchFlow(ctx); decided {
			if !feasible {
				return Estimate{}, false
			}
			return result, true
		}
	}
	paid, ok := g.solve(ctx)
	if !ok {
		return Estimate{}, false
	}
	if paid {
		for _, d := range list {
			// 同一设备两条弧相加才是实际负荷。残量重排可能释放部分原容量。
			if d.next == nil || g.edges[d.arc+3].remaining <= g.edges[d.arc].remaining {
				continue
			}
			id := c.records[d.index].ItemID
			result.Changes = append(result.Changes, Change{d.index, d.item, id, id + 1})
			result.Extra += weight(id+1) - weight(id)
		}
	}
	return result, true
}
