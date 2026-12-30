package build

// 文件职责：核验本地仓储不借用塔间的同名供货与需求，保留普通塔端口校验。
// 使用：在真实端口、净流和同塔身份上交叉检查。边界：不承认任何缺少实际进带的仓储出料。

import (
	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/utils/exact"
)

// stockPort 职责：按最终编号登记仓储出入带。使用：逐条路线认领。边界：两个塔的同一物料仍为不同端点。
type stockPort struct {
	tower, belt int32
	item        int
	output      bool
}

// stationStockPorts 职责：记录尚未由机器行认领的仓储端口。使用：从实物带端反查遗漏。边界：局部验证一次有效。
type stationStockPorts map[stockPort]bool

// stationStockUse 职责：逐塔记录本地供给、需求和唯一工序。使用：不跨库存合并。边界：记录不替代真实带端。
type stationStockUse struct {
	from, to   int
	sent, need materialRate
}

// stationStockProof 职责：按实际物品槽标识本地带。使用：逐规范边分配时过滤可达端点。边界：不能向其它塔借用供给。
type stationStockProof map[*stationTransportLink]bool

// proveStationStock 职责：验证本地库存实际流入流出守恒且由两条不同工序独占。
// 使用：基于真实塔与端口证据，随后仍检查每条带和机器角色。边界：无塔或临时缺失的引用仍由主流程拒绝。
func (b *builder) proveStationStock(indices map[*placed]int, records []blueprint.Building, pending stationStockPorts) (stationStockProof, error) {
	if len(pending) == 0 {
		return nil, nil
	}
	links := b.stationLinks
	heads := map[*placed]bool{}
	var local stationStockProof
	bins := map[[2]int]*stationStockUse{}
	for i := range links {
		l := &links[i]
		index, ok := indices[l.tower]
		belt, found := indices[l.belt]
		if !ok || !found || index < 0 || index >= len(records) || belt < 0 || belt >= len(records) {
			continue
		}
		key := stockPort{records[index].Index, records[belt].Index, l.item, l.output}
		open, known := pending[key]
		if !known {
			continue
		}
		if !open {
			return nil, stockError("同一条仓储带被多次认领")
		}
		pending[key] = false
		if _, ok := indices[l.head]; !ok || heads[l.head] || !b.stockProductionHead(l) {
			return nil, stockError("仓储带没有对应的独立机器行")
		}
		heads[l.head] = true
		if l.owner < 0 || l.sprayRecycle != nil || !exact.IsPositive(l.rate) {
			return nil, stockError("非生产带通过仓储")
		}
		if local == nil {
			local = stationStockProof{}
		}
		local[l] = true
		bin := [2]int{index, l.item}
		u := bins[bin]
		if u == nil {
			u = &stationStockUse{from: -1, to: -1, sent: exact.Zero(), need: exact.Zero()}
			bins[bin] = u
		}
		if l.output {
			if u.from >= 0 && u.from != l.owner {
				return nil, stockError("混收不同生产来源")
			}
			u.from = l.owner
			u.sent = exact.Add(u.sent, l.rate)
		} else {
			if u.to >= 0 && u.to != l.owner {
				return nil, stockError("多个工序共享本地库存")
			}
			u.to = l.owner
			u.need = exact.Add(u.need, l.rate)
		}
	}
	for _, open := range pending {
		if open {
			return nil, stockError("存在未绑定生产工序的仓储带")
		}
	}
	for _, u := range bins {
		if u.from < 0 || u.to < 0 || u.from == u.to || !exact.Equal(u.sent, u.need) {
			return nil, stockError("同塔净流不守恒")
		}
	}
	return local, nil
}

// stockProductionHead 职责：从真实端点追溯所属工序、机器和每排净流。
// 使用：仓储节点的供料必须恰好由本排整机满负荷支持。边界：不同配方的同名物料不能交换带头或虚增交付。
func (b *builder) stockProductionHead(l *stationTransportLink) bool {
	for _, r := range b.machineLines {
		if r == nil || len(r.machines) == 0 || r.info.facts == nil || r.info.MachineCount < 1 {
			continue
		}
		var head []*placed
		capacity := r.info.facts.ConfiguredGrossInputs[l.item]
		if l.output {
			head = r.outputForItem(l.item)
			capacity = r.info.facts.ConfiguredGrossOutputs[l.item]
		} else {
			for i, item := range r.recipe.Items {
				if item == l.item && i < len(r.inputs) {
					head = r.inputs[i]
					break
				}
			}
		}
		if len(head) == 0 || head[0] != l.head {
			continue
		}
		for _, m := range r.machines {
			if m == nil || m.owner != l.owner {
				return false
			}
		}
		if !exact.IsPositive(capacity) {
			return false
		}
		full := exact.Mul(capacity, exact.Frac(int64(len(r.machines)), int64(r.info.MachineCount)))
		return exact.IsPositive(l.rate) && exact.Equal(l.rate, r.info.rowNetRate(l.item, len(r.machines), !l.output)) && exact.Cmp(full, l.rate) >= 0 && (!l.output || exact.Equal(full, l.rate))
	}
	return false
}

// match 职责：物理仓储中的生产和取料端点必须在同一座塔中配对。使用：只过滤内部份额。边界：未使用库存的规范边仍按原有交付规则校验。
func (local stationStockProof) match(src, dst []*stationTransportLink) ([]*stationTransportLink, error) {
	if len(local) == 0 {
		return src, nil
	}
	var tower *placed
	for _, d := range dst {
		if local[d] {
			tower = d.tower
			break
		}
	}
	if tower != nil {
		for _, d := range dst {
			if d.tower != tower || !local[d] {
				return nil, stockError("同一消费工序跨库存取料")
			}
		}
	}
	result := src[:0]
	for _, s := range src {
		if tower == nil && !local[s] || tower != nil && local[s] && s.tower == tower {
			result = append(result, s)
		}
	}
	if tower != nil && len(result) == 0 {
		return nil, stockError("同一库存没有对应的真实供料")
	}
	return result, nil
}
