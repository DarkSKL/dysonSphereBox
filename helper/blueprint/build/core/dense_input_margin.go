package build

// 文件职责：按真实端带结算同料入口净流，识别可尝试重新分担的高负载。
// 使用：为已验收的密铺直连候选提供局部余量信号；边界：不假定内部支路能自由改接，不代替整图运力证明。

import (
	"math/big"

	"DysonSphereBox/utils/exact"
)

// denseInputMargin 职责：返回同料多入口中余量消耗最多的一条端带；使用：以精确净流比较额定容量的 95%，仅排序分数取浮点；边界：总量本身无法保留余量时不作局部再分配建议，不更改硬容量。
func denseInputMargin(ports []BoundaryPort, capacity materialRate) (index, item int, pressure float64) {
	if len(ports) < 2 || capacity == nil || capacity.Sign() <= 0 {
		return
	}
	type inlet struct{ item, building int }
	type totals struct {
		sum   materialRate
		count int
	}
	loads := make(map[inlet]materialRate)
	items := make(map[int]totals)
	for i := range ports {
		p := &ports[i]
		if p.Kind != "external-input" {
			continue
		}
		if p.BuildingIndex < 0 || p.ItemID <= 0 || p.rate == nil || p.rate.Sign() <= 0 {
			return
		}
		key := inlet{p.ItemID, p.BuildingIndex}
		group := items[p.ItemID]
		// 第一次只读原值。复用端带时在独立分数上求和，不可修改规范物流边的流量。
		if loads[key] == nil {
			group.count++
			loads[key] = p.rate
		} else {
			loads[key] = new(big.Rat).Add(loads[key], p.rate)
		}
		if group.sum == nil {
			group.sum = p.rate
		} else {
			group.sum = new(big.Rat).Add(group.sum, p.rate)
		}
		items[p.ItemID] = group
	}
	if len(loads) == len(items) {
		return
	}
	margin := new(big.Rat).Quo(capacity, exact.Int(20))
	limit := new(big.Rat).Sub(capacity, margin)
	peak := limit
	// 按端口顺序破同分，避免依赖 map 遍历顺序。一个物料的剩余能力不用于抵扣另一种物料。
	for i := range ports {
		p := &ports[i]
		if p.Kind != "external-input" {
			continue
		}
		g := items[p.ItemID]
		load := loads[inlet{p.ItemID, p.BuildingIndex}]
		if g.count <= 1 || load.Cmp(peak) <= 0 || g.sum.Cmp(new(big.Rat).Mul(limit, exact.Int(int64(g.count)))) > 0 {
			continue
		}
		peak, index, item = load, p.BuildingIndex, p.ItemID
	}
	if item != 0 {
		excess := new(big.Rat).Sub(peak, limit)
		pressure = min(1, exact.Float64(excess.Quo(excess, margin)))
	}
	return
}
