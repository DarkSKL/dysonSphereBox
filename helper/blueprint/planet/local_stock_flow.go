package planet

// 文件职责：按同货实接塔和实际单程核对本地余料。使用：配船后及每次补塔后。
// 边界：只能证明存在一份可行分配。机位、电网和游戏内派送次序需另行核对。

import (
	"context"
	"fmt"
	"math"
)

// stockLeg 缓存供方最近的未满仓。使用：避免分配整张供需矩阵，仓满后按需刷新。
type stockLeg struct {
	dst int
	one float64
}

// stockUncovered 先就地填仓，再按单程从短到长分派真实余料。返回仍未承接的件数每分钟。
// 使用：保留各供方、需方的实测顺序，等航程按实体编号选择。只修改本轮分配副本。
// 边界：同一对塔的缓冲和去程合并向上取整，不合并不同发货塔的零头，不能重复计在途。
func stockUncovered(ctx context.Context, req *Request, o localStockOrder, stores []int, staged map[int]float64, cargo int, speed float64) (float64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if cargo <= 0 || !(speed > 0 && o.minutes > 0 && o.rate > 0) || math.IsInf(speed+o.minutes+o.rate, 0) {
		return 0, fmt.Errorf("物品 %d 缺少有效缓冲时间、流量或运输科技", o.item)
	}
	need := o.rate
	batch := float64(cargo)
	supply := make([]float64, len(o.sources))
	nearest := make([]stockLeg, len(o.sources))
	var total float64
	for k, s := range o.sources {
		p := stockSlot(req, s.tower, o.item)
		if p == nil || p[1] != 1 || p[2] == 2 || !(s.rate > 0) || math.IsInf(s.rate, 0) ||
			k > 0 && s.tower <= o.sources[k-1].tower {
			return 0, fmt.Errorf("物品 %d 的实接供货槽发生变化或重复", o.item)
		}
		first := staged[s.tower]
		if !(first >= 0 && first <= float64(p[3])) || (first > 0) != (p[2] == 1) {
			return 0, fmt.Errorf("物品 %d 的塔 %d 首发量与实仓不符", o.item, s.tower)
		}
		own := min(need, s.rate, (float64(p[3])-first)/o.minutes)
		need -= own
		supply[k] = s.rate - own
		total += supply[k]
		if supply[k] > 0 && int(p[3]) < cargo {
			return 0, fmt.Errorf("物品 %d 的塔 %d 无法发出一整架", o.item, s.tower)
		}
		nearest[k].dst = -1
	}
	if total+1e-8 < need {
		return 0, fmt.Errorf("物品 %d 的本地实接余量不足", o.item)
	}
	free := make([]int, len(stores))
	for j, tower := range stores {
		p := stockSlot(req, tower, o.item)
		if p == nil || p[1] != 2 || p[2] != 0 || j > 0 && tower <= stores[j-1] {
			return 0, fmt.Errorf("物品 %d 的本需专仓发生变化或重复", o.item)
		}
		free[j] = int(p[3]) / cargo
	}
	for need > 1e-8 {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		best := -1
		for k, s := range o.sources {
			if supply[k] <= 0 {
				continue
			}
			n := &nearest[k]
			if n.dst < 0 || free[n.dst] == 0 {
				n.dst = -1
				for j, tower := range stores {
					if j%256 == 0 && ctx.Err() != nil {
						return 0, ctx.Err()
					}
					if free[j] == 0 {
						continue
					}
					arc := ilsDroneArc(req.Objects[s.tower].First, req.Objects[tower].First)
					one := droneTripMinutes(arc, speed) / 2
					if !(one > 0) || math.IsInf(one, 0) {
						return 0, fmt.Errorf("物品 %d 的单程航时无效", o.item)
					}
					if n.dst < 0 || one < n.one {
						n.dst, n.one = j, one
					}
				}
				if n.dst < 0 {
					return need, nil
				}
			}
			if best < 0 || n.one < nearest[best].one {
				best = k
			}
		}
		if best < 0 {
			return 0, fmt.Errorf("物品 %d 本地余量耗尽后仍有待储货物", o.item)
		}
		n := nearest[best]
		window := o.minutes + n.one
		upper := float64(free[n.dst]) * batch / window
		q := min(need, supply[best], upper)
		batches := math.Ceil(q * window / batch)
		if batches > float64(free[n.dst]) {
			// 保守缩回浮点除法边界，不能将超额架次向下取整。
			q *= 1 - 1e-12
			batches = math.Ceil(q * window / batch)
		}
		if !(q > 0 && batches > 0 && batches <= float64(free[n.dst])) {
			return 0, fmt.Errorf("物品 %d 的剩余仓位无法换算为整架", o.item)
		}
		free[n.dst] -= int(batches)
		supply[best] -= q
		need -= q
	}
	return 0, nil
}
