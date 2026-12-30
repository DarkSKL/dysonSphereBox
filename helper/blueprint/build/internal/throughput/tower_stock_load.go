package throughput

// 文件职责：从成图上游机器的分拣带还原同塔专供行的负荷，避免对确定可按整机分配的工序反复求解。
// 使用：只在成品余量复核、独立库存和有取整余量的工序上尝试。边界：不改变产能、输入总量和任何储运能力。

import "math/big"

// stockLoad 职责：根据接到仓储进带的实际机器确定同一工序各机的统一分担比例。
// 使用：专供机满载，其余同工序按装机比例分担剩余计划。边界：只给出试算，不以此认定运输可行。
// 逻辑流：查找同一条连续传送带 => 找出产出给该带的机组 => 在全部投入和产出同步比例 => 重建固定负荷整网验证。
func (c *circuit) stockLoad() *circuit {
	if c.reporting == nil || len(c.localStock) != 1 || len(c.groups) == 0 {
		return nil
	}
	inlet := map[int]bool{}
	for _, e := range c.links {
		if _, ok := c.localStock[[2]int{e.to, e.item}]; ok && belt(c.records[e.from].ItemID) {
			inlet[c.sites[e.from].rail] = true
		}
	}
	dedicated := map[int]bool{}
	for _, e := range c.links {
		if e.arm >= 0 && c.records[e.from].RecipeID > 0 && belt(c.records[e.to].ItemID) && inlet[c.sites[e.to].rail] {
			dedicated[c.endpoint(e.from, e.item, true)] = true
		}
	}
	for _, g := range c.groups {
		if !c.terminals[g.first].supply {
			continue
		}
		var base big.Rat
		for _, t := range c.terminals[g.first:g.end] {
			if dedicated[t.node] {
				base.Add(&base, t.rate)
			}
		}
		if base.Sign() == 0 {
			continue
		}
		remaining := new(big.Rat).Sub(g.total, &base)
		full := new(big.Rat).Mul(&base, g.margin)
		if remaining.Sign() <= 0 || full.Cmp(g.total) >= 0 {
			return nil
		}
		ratio := new(big.Rat).Sub(g.total, full)
		ratio.Quo(ratio, remaining)
		trial := c.fork()
		// 固定一次分摊，只对原始均摊数据保留松弛求解。任何试算都不能再以专供份额扩大单机上限。
		trial.groups = nil
		for _, m := range c.groups {
			if m.line != g.line {
				continue
			}
			if m.end-m.first != g.end-g.first || m.margin.Cmp(g.margin) != 0 {
				return nil
			}
			var total big.Rat
			for i := m.first; i < m.end; i++ {
				multiplier := ratio
				if dedicated[c.terminals[g.first+i-m.first].node] {
					multiplier = g.margin
				}
				t := &trial.terminals[i]
				t.rate = new(big.Rat).Mul(t.rate, multiplier)
				total.Add(&total, t.rate)
			}
			if total.Cmp(m.total) != 0 {
				return nil
			}
		}
		return trial
	}
	return nil
}
