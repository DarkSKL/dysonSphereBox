package throughput

// 文件职责：核对单座行星内物流站中不经无人机交换的物品槽。
// 使用：物理带口解释和成品运输余量。边界：不为初始库存、外供或其它塔的同品种建立流量。

import "DysonSphereBox/helper/blueprint"

// LocalStockSlot 职责：找出唯一、容量为正且没有供需声明的本地仓储槽号。
// 使用：返回蓝图出口的真实物料槽编号，零表示未识别。边界：不覆盖空槽、同物品重复槽或星际塔。
func LocalStockSlot(t *blueprint.Building, item int) int {
	if t == nil || t.ItemID != 2103 || len(t.Parameters) != 2048 || item <= 0 {
		return 0
	}
	slot := 0
	for i := 0; i < stationSlots(t.ItemID); i++ {
		v := t.Parameters[i*6:]
		if int(v[0]) != item {
			continue
		}
		if slot != 0 || v[1] != 0 || v[2] != 0 || v[3] <= 0 {
			return 0
		}
		slot = i + 1
	}
	return slot
}

// addLocalStock 职责：给本地仓储增加单个无外部源汇的守恒节点。使用：只读核验成品时逐塔录入。
// 边界：不接入同品种公共节点，不改变调档候选的准入条件。
func (c *circuit) addLocalStock(i, item int) bool {
	if c.addSlot(i, item, false) < 0 {
		return false
	}
	if c.localStock == nil {
		c.localStock = make(map[[2]int]uint8)
	}
	c.localStock[[2]int{i, item}] = 0
	return true
}

// bindLocalStock 职责：检查真实进出带均已落在对应塔、对应物料。使用：在端点方向和物料全部解析后执行。
// 边界：只承认实际带边，建图时仍按每一段带及分拣器的原有容量守恒。
func (c *circuit) bindLocalStock() bool {
	if len(c.localStock) == 0 {
		return true
	}
	for _, e := range c.links {
		if e.arm >= 0 {
			continue
		}
		if k := [2]int{e.from, e.item}; station(c.records[e.from].ItemID) && belt(c.records[e.to].ItemID) {
			if _, ok := c.localStock[k]; ok {
				c.localStock[k] |= 1
			}
		}
		if k := [2]int{e.to, e.item}; station(c.records[e.to].ItemID) && belt(c.records[e.from].ItemID) {
			if _, ok := c.localStock[k]; ok {
				c.localStock[k] |= 2
			}
		}
	}
	for _, mask := range c.localStock {
		if mask != 3 {
			return false
		}
	}
	return true
}
