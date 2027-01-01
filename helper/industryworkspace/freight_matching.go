package industryworkspace

// 文件职责：按整塔配对语义为一条航线求解可行分流。使用：双向检查同塔其他货物后分配实物份额。
// 边界：比例用于施工及持续核对。原版按整船调度，不能把表内份额当作固定派遣指令。

import (
	"errors"
	"fmt"
	"math"

	"DysonSphereBox/helper/industryplan"
)

// shareNoise 职责：剔除归一化分流中的浮点残差。使用：识别已占用的塔对。边界：仍按原始合同复算总量和船时。
const shareNoise = 1e-13

// errFreightSplit 职责：标记固定收货比例无解。使用：仅这种退件可转入多来源配平。边界：无相容实体或配船错误直接退件。
var errFreightSplit = errors.New("相容站对无法按统一收货比例分配")

// towerLink 职责：用同一键记录两个方向的物理连接。使用：实物有货物无法分流时，整对撤下。边界：不以星号替代塔号。
type towerLink [2]*freightTower

// freightLink 职责：把相反方向归到同一站对。使用：局部重排。边界：跨星合同的两端一定是不同星球。
func freightLink(a, b *freightTower) towerLink {
	if a.id > b.id {
		return towerLink{b, a}
	}
	return towerLink{a, b}
}

// validSailingShare 识别可实际派船的份额，零仅用于标明此槽不参与当前方向。
func validSailingShare(f float64) bool {
	return f > shareNoise && f <= 1+1e-9
}

// compatiblePair 职责：按原版站对站航线同时检查两个方向的所有相反远程货槽。
// 使用：过滤会开放合同外运输的塔对。边界：一座塔有船，另一座不装船也可形成反向匹配。
func compatiblePair(a, b *freightTower, contracts map[laneKey]bool) (allowed, shared bool, conflict *freightSlot) {
	count := 0
	for _, src := range []*freightTower{a, b} {
		dst := b
		if src == b {
			dst = a
		}
		for i := range src.slots {
			s := &src.slots[i]
			if s.remote != 1 || s.item <= 0 {
				continue
			}
			d := dst.slot(s.item)
			if d == nil || d.remote != 2 {
				continue
			}
			// 同一站对会同时开放其它货物。已按航程分塔时，别的发货塔有合同不能替本槽放行。
			if !contracts[laneKey{src.id, dst.id, s.item}] || s.capacity <= 0 || d.capacity <= 0 || !(s.load > 0) || math.IsInf(s.load, 0) ||
				d.batches <= 0 || !(d.limit > 0) || len(s.sailings) != 0 && !validSailingShare(s.sailings[dst.id]) {
				return false, false, s
			}
			count++
		}
	}
	return count > 0, count > 1, nil
}

// laneSupply 职责：给单线匹配和多来源配平提供相同的逐槽份额。使用：先核整星船时，再按目的星取已签份额。
// 边界：未分航程的槽沿用船时占比。已分航程但没有该去向的槽保留原下标，不能把缺失的份额摊给其它塔。
func laneSupply(l *freightLane, src []*freightSlot) ([]float64, float64, error) {
	var offered float64
	for _, s := range src {
		if !(s.load > 0) {
			return nil, 0, fmt.Errorf("星球 %d 物品 %d 的发货船时无效", l.key.from, l.key.item)
		}
		offered += s.load
	}
	if !(offered > 0) || math.IsInf(offered, 0) {
		return nil, 0, fmt.Errorf("星球 %d 物品 %d 的实配总船时无效", l.key.from, l.key.item)
	}
	supply := make([]float64, len(src))
	var total float64
	for i, s := range src {
		f := s.load / offered
		if len(s.sailings) != 0 {
			f = s.sailings[l.key.to]
			if f != 0 && !validSailingShare(f) {
				return nil, 0, fmt.Errorf("星球 %d 至 %d 物品 %d 的分航程份额无效", l.key.from, l.key.to, l.key.item)
			}
		}
		supply[i] = f
		total += f
	}
	if !freightEqual(total, 1) {
		return nil, 0, fmt.Errorf("星球 %d 至 %d 物品 %d 的实配份额合计 %g", l.key.from, l.key.to, l.key.item, total)
	}
	return supply, offered, nil
}

// pairLane 职责：固定每个发货槽分担的船时，结合可核销的整船额度与直接消纳量给出接收上限。
// 使用：去程预订单按星球对先取整。边界：同一收端货种所有航线共用比例上限，故不会多次借用相同的空仓。
// 逻辑流：1. 按船时确定供给 => 2. 取接货容量和带路上限交集 => 3. 优先少建站对，冲突时用增广路换塔。
func pairLane(l *freightLane, src, dst []*freightSlot, load float64, c industryplan.InboundCargo, contracts map[laneKey]bool, group bool, excluded map[towerLink]bool) ([]freightRow, error) {
	if len(src) == 0 || len(dst) == 0 || !(load > 0 && c.Batches > 0 && c.RatePerMinute > 0) || math.IsInf(c.RatePerMinute, 0) {
		return nil, fmt.Errorf("缺少有船时的远供槽或能接收整船的远需槽")
	}
	supply, offered, err := laneSupply(l, src)
	if err != nil {
		return nil, err
	}
	if !freightEqual(offered, load) {
		return nil, fmt.Errorf("需要 %g 艘船时，实配 %g", load, offered)
	}
	room := make([]float64, len(dst))
	var capacity float64
	for j, d := range dst {
		room[j] = min(float64(d.batches)/float64(c.Batches), d.limit/c.RatePerMinute)
		capacity += room[j]
	}
	if !(capacity >= 1-1e-9/float64(c.Batches)) {
		return nil, fmt.Errorf("实物收货槽按整船预订和消纳上限只能接收 %g%%", 100*capacity)
	}
	var blocked, shared bool
	allowed := make([][]bool, len(src))
	var common [][2]int
	for i, s := range src {
		if supply[i] == 0 {
			continue
		}
		allowed[i] = make([]bool, len(dst))
		var conflict *freightSlot
		var possible bool
		for j, d := range dst {
			ok, multi, extra := compatiblePair(s.tower, d.tower, contracts)
			if j == 0 {
				conflict = extra
			}
			possible = possible || ok
			allowed[i][j] = ok && !excluded[freightLink(s.tower, d.tower)]
			blocked = blocked || !allowed[i][j]
			if allowed[i][j] && multi {
				shared = true
				common = append(common, [2]int{i, j})
			}
		}
		if !possible && conflict != nil {
			t, u := s.tower, dst[0].tower
			return nil, fmt.Errorf("第 %d 张发货塔 #%d 槽 %d 与全部 %d 个收货槽均不相容，例如第 %d 张收货塔 #%d 槽 %d 会同时开放星球 %d 的物品 %d，缺少对应合同、船时或接收额度", t.sheet, t.index, s.number, len(dst), u.sheet, u.index, dst[0].number, conflict.tower.id, conflict.item)
		}
	}
	var rows []freightRow
	add := func(i, j int, f float64) {
		if f > shareNoise {
			rows = append(rows, freightRow{l, src[i], dst[j], f})
		}
	}
	if blocked {
		// 每条航线即使占用自己的全部比例上限，叠加后仍不超过各塔实物容量。
		if group {
			return nil, fmt.Errorf("指定站组会放开无法配船的额外货物")
		}
		if err := rerouteFreight(src, dst, supply, room, allowed, common, add); err != nil {
			return nil, err
		}
	} else if group || shared {
		// 共组或同时运多种货物的塔对会开放全部匹配，表中给出每个有效方向的份额。
		for i, x := range supply {
			for j, y := range room {
				add(i, j, x*(y/capacity))
			}
		}
	} else {
		// 两份有序清单做区间交集，一条航线至多建立发送塔数加接收塔数减一条站对。
		for j := range room {
			room[j] /= capacity
		}
		for i, j := 0, 0; i < len(src) && j < len(dst); {
			f := min(supply[i], room[j])
			add(i, j, f)
			supply[i] -= f
			room[j] -= f
			if supply[i] <= 0 {
				i++
			}
			if room[j] <= 0 {
				j++
			}
		}
	}
	return rows, nil
}

// rerouteFreight 职责：处理部分站对会连带放开额外货种的情形。使用：在允许的连边上反向撤回早先分配，腾出受限槽。
// 边界：不改变发货塔的物量、曲速、船时。没有足量相容接收端时拒绝该分配。
func rerouteFreight(src, dst []*freightSlot, supply, room []float64, allowed [][]bool, common [][2]int, add func(int, int, float64)) error {
	flow := make([][]float64, len(src))
	for i := range src {
		flow[i] = make([]float64, len(dst))
	}
	for start := range src {
		for supply[start] > 0 {
			parent, via := make([]int, len(dst)), make([]int, len(src))
			queue := []int{start}
			via[start] = -1
			last := -1
			for len(queue) > 0 && last < 0 {
				i := queue[0]
				queue = queue[1:]
				for j := range dst {
					if parent[j] != 0 {
						continue
					}
					if !allowed[i][j] {
						continue
					}
					parent[j] = i + 1
					if room[j] > 0 {
						last = j
						break
					}
					for k := range src {
						if via[k] == 0 && flow[k][j] > 0 {
							via[k] = j + 1
							queue = append(queue, k)
						}
					}
				}
			}
			if last < 0 {
				if supply[start] <= shareNoise {
					break
				}
				t := src[start].tower
				return fmt.Errorf("第 %d 张发货塔 #%d 无法分配剩余 %g%% 的船时：%w", t.sheet, t.index, 100*supply[start], errFreightSplit)
			}
			f := math.Min(room[last], supply[start])
			for i := parent[last] - 1; i != start; {
				j := via[i] - 1
				f = min(f, flow[i][j])
				i = parent[j] - 1
			}
			room[last] -= f
			supply[start] -= f
			for j := last; ; {
				i := parent[j] - 1
				flow[i][j] += f
				if i == start {
					break
				}
				j = via[i] - 1
				flow[i][j] -= f
			}
		}
	}
	shareCommonPairs(flow, room, allowed, common)
	for i, row := range flow {
		for j, f := range row {
			add(i, j, f)
		}
	}
	return nil
}
