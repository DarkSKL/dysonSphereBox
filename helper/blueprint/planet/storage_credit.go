package planet

// 文件职责：按实际留下的货物流量核算直连库存。使用：制造带口和矿机带口共用。
// 边界：已直发或已在另一份合同中使用的仓容不再计入；本地缺口仍由独立本需塔补足。
import "DysonSphereBox/helper/industryplan"

// storageCredit 只登记这个带口在缓冲期内可能装入的件数。同一塔多条带路先按小数扣减，整单汇总时再取整。
// 其它端口没有余料的时长约定，仍按实物空位扣账。
func storageCredit(want industryplan.Port, rate, available, missing float64) float64 {
	if !(rate > 0 && available > 0 && missing > 0) {
		return 0
	}
	n := min(available, missing)
	if want.Kind == "storage" && want.RatePerMinute > 0 {
		n = min(n, float64(want.StorageItems)*(rate/want.RatePerMinute))
	}
	return n
}

// mineStockSlot 记录扣除外送和本星消耗后仍有余料的矿路。一个接驳塔只能登记一次。
type mineStockSlot struct{ rate, free float64 }

// miningStorageSlots 按直发的同一顺序扣除已有出货；最后一台矿机超过合同的额定部分不能用来多签仓位。
func miningStorageSlots(req *Request, mining []MiningCoverage, sent, remaining float64) []mineStockSlot {
	var slots []mineStockSlot
	for _, m := range mining {
		if remaining <= 1e-8 {
			break
		}
		skip := min(m.RatePerMinute, sent)
		sent -= skip
		rate := min(remaining, m.RatePerMinute-skip)
		if rate <= 0 {
			continue
		}
		free := req.Objects[m.BuildingIndex+1].Building.Parameters[3]
		slots = append(slots, mineStockSlot{rate: rate, free: float64(free)})
		remaining -= rate
	}
	return slots
}

// takeMiningStock 按实物流量扣减每座矿塔的出货与余仓，不把另一个矿堆的空位作为本塔的直接库存。
func takeMiningStock(slots []mineStockSlot, p industryplan.Port, rate float64, missing int) float64 {
	total := 0.
	for j := range slots {
		if rate <= 1e-8 {
			break
		}
		use := min(rate, slots[j].rate)
		add := storageCredit(p, use, slots[j].free, float64(missing)-total)
		slots[j].rate -= use
		slots[j].free -= add
		total += add
		rate -= use
	}
	return total
}
