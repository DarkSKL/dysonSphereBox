package throughput

// 文件职责：还原蓝图带线、有向分拣和塔口的实际连通性。
// 使用：实体录入后解析各段物料。边界：物料歧义或未覆盖的连接均不提档。

// belt 职责：识别带。使用：选择逐段容量。边界：只支持原版三级。
func belt(id int16) bool { return id >= 2001 && id <= 2003 }

// arm 职责：识别爪。使用：核对物理连接。边界：已用的四级爪按零科技核算。
func arm(id int16) bool { return id >= 2011 && id <= 2014 }

// station 职责：识别本地或星际塔。使用：解析真实出带槽。边界：不覆盖轨道站。
func station(id int16) bool { return id == 2103 || id == 2104 }

// stationSlots 职责：给出可用库存槽数。使用：解析塔设置。边界：仅对已识别型号调用。
func stationSlots(id int16) int {
	if id == 2103 {
		return 4
	}
	return 5
}

// endpoint 职责：定位一条有向运输边的物料结点。使用：机器查实际配方方向，带按进出侧取点。边界：站内进出带口和外部供需分别核对。
func (c *circuit) endpoint(i, item int, out bool) int {
	if item <= 0 {
		return -1
	}
	s := &c.sites[i]
	if r := c.root(i); r >= 0 {
		if c.sites[r].label != item {
			return -1
		}
		if out {
			return s.out
		}
		return s.in
	}
	for _, f := range s.slots {
		if f.item == item && (station(c.records[i].ItemID) || f.supply == out) {
			return f.node
		}
	}
	return -1
}

// boundary 职责：按真实落点接入原料、目标和剩余。使用：带口不跳过带自身限流。边界：不额外创造塔或仓的供给。
func (c *circuit) boundary(p Port) bool {
	if !c.valid(p.Index) || p.Rate == nil || p.Rate.Sign() <= 0 {
		return false
	}
	i := c.sites[p.Index].origin
	if _, internal := c.localStock[[2]int{i, p.Item}]; internal {
		return false
	}
	// 挂配送器的仓按库存供需校验，普通箱只在成图复核时按显式端口进出，不补充隐含库存。
	if station(c.records[i].ItemID) || c.records[i].ItemID == 2101 && (c.reporting == nil || len(c.sites[i].slots) != 0) {
		found := false
		for _, s := range c.sites[i].slots {
			if s.item == p.Item && s.supply != p.Supply {
				found = true
			}
		}
		if !found {
			return false
		}
	} else if c.root(i) < 0 {
		return false
	}
	if !c.tag(i, p.Item) {
		return false
	}
	v := c.endpoint(i, p.Item, !p.Supply)
	if v < 0 {
		return false
	}
	c.terminals = append(c.terminals, terminal{v, p.Supply, p.Rate})
	return true
}

// beltLink 职责：还原一端带连接及塔口方向。使用：双边都描述的同一连接只计一次。边界：不把物料编号当库存槽序。
func (c *circuit) beltLink(i int, out bool, used map[int]uint16) bool {
	b := c.records[i]
	j, port := int(b.InputObjIdx), int(b.InputFromSlot)
	if out {
		j, port = int(b.OutputObjIdx), int(b.OutputToSlot)
	}
	if j < 0 {
		return true
	}
	if !c.valid(j) || i == j {
		return false
	}
	other := c.records[j]
	if station(other.ItemID) {
		if port < 0 || port >= 12 || used[j]&(1<<port) != 0 {
			return false
		}
		used[j] |= 1 << port
		k := 192 + port*4
		if out {
			if other.Parameters[k] != 2 {
				return false
			}
		} else {
			slot := int(other.Parameters[k+1]) - 1
			if other.Parameters[k] != 1 || slot < 0 || slot >= stationSlots(other.ItemID) || !c.tag(i, int(other.Parameters[6*slot])) {
				return false
			}
		}
	} else {
		if c.root(j) < 0 || !c.join(i, j) {
			return false
		}
		if !out && belt(other.ItemID) && int(other.OutputObjIdx) == i {
			return true
		}
	}
	if !out {
		i, j = j, i
	}
	c.links = append(c.links, link{i, j, -1, 0})
	return true
}

// armItem 职责：用过滤器或唯一配方交集确定分拣物料。使用：后续还将对照带上标签。边界：不随意从多种产物中选取一种。
func (c *circuit) armItem(from, to, filter int) int {
	if filter > 0 {
		return filter
	}
	key := 0
	for _, i := range []int{from, to} {
		if c.records[i].RecipeID <= 0 {
			continue
		}
		for _, s := range c.sites[i].slots {
			if s.supply != (i == from) {
				continue
			}
			if c.records[to].RecipeID > 0 && c.endpoint(to, s.item, false) < 0 {
				continue
			}
			if c.records[from].RecipeID > 0 && c.endpoint(from, s.item, true) < 0 {
				continue
			}
			if key != 0 && s.item != key {
				return 0
			}
			key = s.item
		}
	}
	return key
}

// connect 职责：核实物料和有向连接。使用：机器、塔、仓、端口全部录入后执行。边界：任何断开的端点都不能作为无限源汇。
func (c *circuit) connect(ports []Port) bool {
	used := map[int]uint16{}
	for _, p := range ports {
		if !c.boundary(p) {
			return false
		}
	}
	for i, b := range c.records {
		if belt(b.ItemID) {
			if !c.beltLink(i, false, used) || !c.beltLink(i, true, used) {
				return false
			}
		}
	}
	for i, b := range c.records {
		if belt(b.ItemID) {
			c.sites[i].rail = c.root(i)
		}
	}
	for i, b := range c.records {
		if arm(b.ItemID) {
			if !c.valid(int(b.InputObjIdx)) || !c.valid(int(b.OutputObjIdx)) || len(b.Parameters) == 0 || b.Parameters[0] < 1 || b.Parameters[0] > 3 {
				return false
			}
			a, z := c.sites[b.InputObjIdx].origin, c.sites[b.OutputObjIdx].origin
			if a == z || station(c.records[a].ItemID) || station(c.records[z].ItemID) || !c.join(a, z) {
				return false
			}
			item := c.armItem(a, z, int(b.FilterID))
			if item > 0 && (!c.tag(a, item) || !c.tag(z, item)) {
				return false
			}
			c.links = append(c.links, link{a, z, i, item})
		}
	}
	for i := range c.links {
		e := &c.links[i]
		if e.item == 0 {
			r := c.root(e.from)
			if r < 0 {
				r = c.root(e.to)
			}
			if r < 0 {
				return false
			}
			e.item = c.sites[r].label
		}
		if c.endpoint(e.from, e.item, true) < 0 || c.endpoint(e.to, e.item, false) < 0 {
			return false
		}
	}
	return c.bindLocalStock()
}
