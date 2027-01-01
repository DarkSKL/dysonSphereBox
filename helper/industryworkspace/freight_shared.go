package industryworkspace

// 文件职责：让同一对站的所有双向相反货槽都有真实的分流份额。使用：多货共塔且部分塔对不相容的分配。
// 边界：只在同一对星球的原合同内调配。不能独立关闭整塔航线上的某种货物。

import (
	"context"
	"fmt"

	"DysonSphereBox/helper/industryplan"
)

// shareCommonPairs 职责：把有运量余地的共享边纳入同一份可行解。使用：受限站对完成首轮配平后。
// 边界：所有增量都来自实体槽余量或可移走的既有货量，不用极小常数填充配对表。
// 逻辑流：1. 对每条缺失的共享边找最宽的回调路径 => 2. 在同一原始分流上分别算足可调量 => 3. 取各可行方案与原方案的平均。
func shareCommonPairs(flow [][]float64, room []float64, allowed [][]bool, common [][2]int) {
	n := len(flow)
	spare := n + len(room)
	var delta [][]float64
	plans := 1
	for _, edge := range common {
		i, j := edge[0], edge[1]
		if flow[i][j] > shareNoise {
			continue
		}
		// 加入 i→j 必须能从收方 j 回到发方 i。经过公共余量点时，可把原有份额移到另一个可用收件槽。
		begin := n + j
		width, parent, done := make([]float64, spare+1), make([]int, spare+1), make([]bool, spare+1)
		width[begin] = 1
		for {
			u := -1
			for k, w := range width {
				if !done[k] && w > shareNoise && (u < 0 || w > width[u]) {
					u = k
				}
			}
			if u < 0 || u == i {
				break
			}
			done[u] = true
			relax := func(v int, cap float64) {
				if next := min(width[u], cap); next > width[v] {
					width[v], parent[v] = next, u
				}
			}
			switch {
			case u == spare:
				for k := range room {
					relax(n+k, 1)
				}
			case u < n:
				for k, ok := range allowed[u] {
					if ok {
						relax(n+k, 1)
					}
				}
			default:
				for k := range flow {
					relax(k, flow[k][u-n])
				}
				relax(spare, room[u-n])
			}
		}
		change := width[i]
		if change <= shareNoise {
			continue
		}
		if delta == nil {
			delta = make([][]float64, n)
			for k := range delta {
				delta[k] = make([]float64, len(room))
			}
		}
		plans++
		delta[i][j] += change
		for v := i; v != begin; v = parent[v] {
			u := parent[v]
			if u < n {
				delta[u][v-n] += change
			}
			if v < n {
				delta[v][u-n] -= change
			}
		}
	}
	for i, row := range delta {
		for j, v := range row {
			flow[i][j] += v / float64(plans)
		}
	}
}

// missingSharedLinks 职责：核对每条已选站对的两个方向。使用：合并同一对星之间的所有货物后。
// 边界：只承认真实塔对和货槽的分配，同星其他塔承担同一合同不能替代本塔。
func missingSharedLinks(rows []freightRow) map[towerLink]bool {
	assigned := map[[2]*freightSlot]bool{}
	active := map[towerLink]bool{}
	for _, r := range rows {
		if r.share <= shareNoise {
			continue
		}
		assigned[[2]*freightSlot{r.from, r.to}] = true
		active[freightLink(r.from.tower, r.to.tower)] = true
	}
	missing := map[towerLink]bool{}
	for pair := range active {
		for k, from := range pair {
			for i := range from.slots {
				s := &from.slots[i]
				if s.item <= 0 || s.remote != 1 || s.capacity <= 0 {
					continue
				}
				d := pair[1-k].slot(s.item)
				if d != nil && d.remote == 2 && d.capacity > 0 && !assigned[[2]*freightSlot{s, d}] {
					missing[pair] = true
				}
			}
		}
	}
	return missing
}

// pairPlanetLanes 职责：在同一对星球内协调全部正反向货物。使用：逐塔施工表最终合并前。
// 边界：缺少可调量的站对只能整体撤下，每轮排除至少一对，不影响其他星球的船时及接收份额。
func pairPlanetLanes(ctx context.Context, lanes []*freightLane, sources, sinks map[freightKey][]*freightSlot, loads map[freightKey]float64, inbound map[freightKey]industryplan.InboundCargo, contracts map[laneKey]bool, group bool) ([]freightRow, error) {
	excluded := map[towerLink]bool{}
	for {
		var rows []freightRow
		for _, l := range lanes {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			src, dst := freightKey{l.key.from, l.key.item}, freightKey{l.key.to, l.key.item}
			part, err := pairLane(l, sources[src], sinks[dst], loads[src], inbound[dst], contracts, group, excluded)
			if err != nil {
				return nil, fmt.Errorf("星球 %d 至 %d 的物品 %d：%w", l.key.from, l.key.to, l.key.item, err)
			}
			rows = append(rows, part...)
		}
		missing := missingSharedLinks(rows)
		if len(missing) == 0 {
			return rows, nil
		}
		if group {
			return nil, fmt.Errorf("星球 %d 与 %d 的共组站对无法分配全部匹配货物", lanes[0].key.from, lanes[0].key.to)
		}
		for pair := range missing {
			excluded[pair] = true
		}
	}
}
