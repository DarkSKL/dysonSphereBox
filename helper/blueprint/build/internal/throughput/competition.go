package throughput

// 文件职责：识别同一产出带上多路转接时，提速一路可能导致另一路欠供的情况。
// 使用：可行流找到之后、拟定运输建议之前。边界：用按爪能力分配的压力场景作否决，不把静态分流当作游戏调度。

import "math/big"

// bindTransfers 职责：用原图等跨度台数恢复各支路的比较基准。使用：完成实体连接核对后调用。边界：不接受机器臂、仓臂或缩减原能力的合并。
func (c *circuit) bindTransfers(before []Transfer, percent int) bool {
	c.prior = make(map[int]*big.Rat, len(before))
	ratio := big.NewRat(int64(percent), 100)
	for _, e := range before {
		if !c.valid(e.Index) || e.Count < 1 || e.Count > 4 || e.From < 2011 || e.From > 2012 || c.prior[e.Index] != nil {
			return false
		}
		b := c.records[e.Index]
		if b.ItemID <= e.From || b.ItemID > 2013 || !c.valid(int(b.InputObjIdx)) || !c.valid(int(b.OutputObjIdx)) || !belt(c.records[b.InputObjIdx].ItemID) || !belt(c.records[b.OutputObjIdx].ItemID) || len(b.Parameters) == 0 {
			return false
		}
		span := int(b.Parameters[0])
		if span < 1 || span > 3 || e.Count > 1 && span != 1 {
			return false
		}
		old, next := capacity(e.From, span, ratio), capacity(b.ItemID, span, ratio)
		if old == nil || next == nil || old.Mul(old, big.NewRat(int64(e.Count), 1)).Cmp(next) > 0 {
			return false
		}
		c.prior[e.Index] = old
	}
	return true
}

// withdrawal 职责：记录一个连续带目的地的计划取货与升档前后能力。使用：同一目的地的并联爪合并。边界：不跨源带合并。
type withdrawal struct {
	load, before, after big.Rat
}

// competing 职责：检查一条支路的分配份额是否因提速跌破计划。使用：对同一源带的转接量分别按新旧容量分摊。边界：仅识别新增风险。
func competing(branches map[int]*withdrawal) bool {
	if len(branches) < 2 {
		return false
	}
	var total, before, after big.Rat
	for _, x := range branches {
		total.Add(&total, &x.load)
		before.Add(&before, &x.before)
		after.Add(&after, &x.after)
	}
	var a, b big.Rat
	for _, x := range branches {
		// 旧支路从有富余变为刚好够用，也可能因同带抢料而实际欠供。
		prev := a.Mul(&x.before, &total).Cmp(b.Mul(&x.load, &before))
		next := a.Mul(&x.after, &total).Cmp(b.Mul(&x.load, &after))
		if prev >= 0 && next < prev && next <= 0 {
			return true
		}
	}
	return false
}

// shareRisk 职责：保护多个工序从同一产出带分流时的原有取货份额。使用：只对存在余量机器的带间升档应用。
// 边界：外部补给、单支路及同一支路并联不因本检查被拒绝。原建议存在争用时仍返回风险，独立保存符合条件的备选。
func (c *circuit) shareRisk(devices []device, proposal Estimate) bool {
	var upgraded map[int]bool
	for _, e := range proposal.Changes {
		b := c.records[e.Index]
		if !arm(b.ItemID) || !belt(c.records[b.InputObjIdx].ItemID) || !belt(c.records[b.OutputObjIdx].ItemID) {
			continue
		}
		if upgraded == nil {
			upgraded = map[int]bool{}
		}
		upgraded[e.Index] = true
	}
	if len(upgraded) == 0 && len(c.prior) == 0 {
		return false
	}
	source, spare := map[int]bool{}, map[int]bool{}
	for _, e := range c.links {
		if e.arm < 0 {
			continue
		}
		if c.records[e.from].RecipeID > 0 && belt(c.records[e.to].ItemID) {
			source[c.sites[e.to].rail] = true
		}
		if c.sites[e.to].spare && belt(c.records[e.from].ItemID) {
			spare[c.sites[e.from].rail] = true
		}
	}
	tracks := map[int]map[int]*withdrawal{}
	track := func(i int) {
		b := c.records[i]
		s, d := c.sites[b.InputObjIdx].rail, c.sites[b.OutputObjIdx].rail
		if source[s] && spare[d] {
			tracks[s] = map[int]*withdrawal{}
		}
	}
	for i := range upgraded {
		track(i)
	}
	for i := range c.prior {
		track(i)
	}
	if len(tracks) == 0 {
		return false
	}
	for _, dev := range devices {
		b := c.records[dev.index]
		if !arm(b.ItemID) || !belt(c.records[b.InputObjIdx].ItemID) || !belt(c.records[b.OutputObjIdx].ItemID) {
			continue
		}
		m := tracks[c.sites[b.InputObjIdx].rail]
		if m == nil {
			continue
		}
		destination := c.sites[b.OutputObjIdx].rail
		if m[destination] == nil {
			m[destination] = new(withdrawal)
		}
		x := m[destination]
		n := c.flow.edges[dev.arc+1].remaining
		if dev.next != nil {
			n += c.flow.edges[dev.arc+3].remaining
		}
		x.load.Add(&x.load, big.NewRat(n, c.scale))
		old := c.prior[dev.index]
		if old == nil {
			old = dev.base
		}
		x.before.Add(&x.before, old)
		v := dev.base
		if upgraded[dev.index] {
			v = dev.next
		}
		x.after.Add(&x.after, v)
	}
	// risks 职责：标出原建议会压缩其他支路份额的干线。使用：一次性收齐并复核全部支路。边界：无风险时不分配。
	var risks map[int]bool
	for source, m := range tracks {
		if competing(m) {
			if c.reserve == nil || len(c.prior) > 0 {
				return true
			}
			if risks == nil {
				risks = map[int]bool{}
			}
			risks[source] = true
		}
	}
	if len(risks) == 0 {
		return false
	}
	// 消费者可能同时争用不同物料。受检的多分支主带只要有一条未触发份额保护，便不混入这次等比补偿。
	for source, m := range tracks {
		if len(m) > 1 && !risks[source] {
			return true
		}
	}
	c.reserveTransfers(devices, proposal, upgraded, risks)
	// 原来的不均衡升档仍然不通过。由外层确认常规路线都不可行后才允许取候补。
	return true
}

// reserveTransfers 职责：把出现份额风险的同源带间分拣器统一提一级，保持各支路原有的额定能力比例。
// 使用：仅在完整求流通过而单独提速会抢料时，检查每条受影响支路，保留新增设备权重较小的候补。
// 边界：不能遗漏箱臂、机器直取、跨距或不同倍率；只增加现有弧的容量，不新增供给或改变需求。用料、几何和所有外口仍由定稿流程重验。
// 逻辑流：1. 核对源带所有取料点 => 2. 验证原型和精确倍数 => 3. 补齐未升档的平行臂 => 4. 记账并比较备用方案。
func (c *circuit) reserveTransfers(devices []device, proposal Estimate, upgraded, risks map[int]bool) {
	// doubled 职责：核对单台新旧型号的精确能力比。使用：复用临时分数。边界：严禁修改已缓存的原型能力。
	var doubled big.Rat
	more := 0
	for _, dev := range devices {
		b := c.records[dev.index]
		if !arm(b.ItemID) || !belt(c.records[b.InputObjIdx].ItemID) || !risks[c.sites[b.InputObjIdx].rail] {
			continue
		}
		if !belt(c.records[b.OutputObjIdx].ItemID) || dev.next == nil || b.ItemID > 2012 ||
			int(b.FilterID) != dev.item || len(b.Parameters) != 1 || b.Parameters[0] != 1 || doubled.Add(dev.base, dev.base).Cmp(dev.next) != 0 {
			return
		}
		if upgraded[dev.index] {
			continue
		}
		proposal.Changes = append(proposal.Changes, Change{dev.index, dev.item, b.ItemID, b.ItemID + 1})
		proposal.Extra += weight(b.ItemID+1) - weight(b.ItemID)
		more++
	}
	if more > 0 && (len(c.reserve.Changes) == 0 || proposal.Extra < c.reserve.Extra || proposal.Extra == c.reserve.Extra && len(proposal.Changes) < len(c.reserve.Changes)) {
		*c.reserve = proposal
	}
}
