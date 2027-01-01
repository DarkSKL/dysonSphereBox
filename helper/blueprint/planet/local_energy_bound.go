package planet

// 文件职责：在原整星预算不足时，按实物塔对和合同限额收紧无人机持续耗电上界。
// 使用：在 measureLocalFreight 已成功的同一份图纸上调用。结果只替代整星配送项。
// 边界：不改变实际配机、充电档位及逐站上限，不把一种可行配对当成游戏必选的路径。

import (
	"maps"
	"math"
	"slices"
	"sort"

	"DysonSphereBox/helper/industryplan"
)

// tightLocalDronePowerMW 只对已核验的货流求上界，未定货流沿用原告警与预算。
// 逐项重放原计费，若图纸、整星读数或已签货流不符，仍保留原预算。
func tightLocalDronePowerMW(req *Request, plan industryplan.PlanetPlan, actual *industryplan.PlanetActual, cargo int) float64 {
	original := req.dronePowerMW
	if !(original > 0) || math.IsInf(original, 0) || actual == nil || cargo <= 0 {
		return original
	}
	slots := localFreightSlots(req, plan, actual, cargo)
	var previous, bound float64
	checked := 0
	// 限制整星塔对表规模及增广轮次总工作量。耗尽增广预算时现有对偶解仍然有效。
	pairsLeft, scansLeft := 1<<17, 1<<21
	for _, item := range slices.Sorted(maps.Keys(slots)) {
		g := slots[item]
		if g.unknown || len(g.sources) == 0 || len(g.sinks) == 0 {
			continue
		}
		rate := g.transferRate()
		if rate <= 1e-8 {
			continue
		}
		if checked >= len(actual.LocalFreight) || actual.LocalFreight[checked].ItemID != item ||
			actual.LocalFreight[checked].RatePerMinute != rate || math.IsInf(rate, 0) ||
			len(g.sources) > pairsLeft/len(g.sinks) {
			return original
		}
		checked++
		pairs := len(g.sources) * len(g.sinks)
		pairsLeft -= pairs
		old, next := localEnergyBudget(req, g, rate, float64(cargo), &scansLeft)
		if !(next >= 0) || !(old >= next) {
			return original
		}
		previous += old
		bound = energyUp(bound + next)
	}
	if checked != len(actual.LocalFreight) || previous != original {
		return original
	}
	return min(original, bound)
}

// energyUp 将非负上界的乘、加、除结果向上包住一次浮点舍入。
func energyUp(x float64) float64 { return math.Nextafter(x, math.Inf(1)) }

// localEnergyScale 用二进制定点数向上取整往返消耗。原版最大弧长为 226.2π，单批往返计费低于 30 MJ。
const localEnergyScale = 1 << 32

// localEnergyBudget 重放本货种两侧最远弧长的旧上界，并在有多种配对时求更紧的证据。
// 这里的 g 是重新读槽得到的临时对象，排序和写入弧长不影响原配机数据。
func localEnergyBudget(req *Request, g *localCargoSlots, rate, cargo float64, scansLeft *int) (float64, float64) {
	rows, cols := len(g.sources), len(g.sinks)
	var costs []int64
	if rows > 1 && cols > 1 && *scansLeft >= rows*cols {
		costs = make([]int64, rows*cols)
	}
	for i := range g.sources {
		s := &g.sources[i]
		for j := range g.sinks {
			d := &g.sinks[j]
			if !(s.rate >= 0) || !(d.rate >= 0) || math.IsInf(s.rate, 0) || math.IsInf(d.rate, 0) {
				return 0, math.NaN()
			}
			if s.rate == 0 || d.rate == 0 || s.tower == d.tower {
				continue
			}
			arc := ilsDroneArc(req.Objects[s.tower].First, req.Objects[d.tower].First)
			if !(arc >= 0 && arc <= 226.2*math.Pi) {
				return 0, math.NaN()
			}
			s.arc, d.arc = max(s.arc, arc), max(d.arc, arc)
			if costs != nil {
				costs[i*cols+j] = int64(math.Ceil(energyUp(.8+energyUp(.04*arc)) * localEnergyScale))
			}
		}
	}
	next := math.Inf(1)
	if costs != nil {
		next = droneTransportBound(g.sources, g.sinks, costs, rate, cargo, scansLeft)
	}
	endBudget := func(side []localDroneEndpoint) float64 {
		sort.SliceStable(side, func(i, j int) bool { return side[i].arc > side[j].arc })
		left, mw := rate, 0.0
		for _, p := range side {
			used := min(left, p.rate)
			mw += used / cargo * (.8 + .04*p.arc) / 60
			left -= used
		}
		return mw
	}
	old := min(endBudget(g.sources), endBudget(g.sinks))
	return old, min(old, next)
}

// droneTransportBound 用运输问题的对偶限制任意配对的最大耗电。
// 若每个塔对的单批消耗 c[i,j] ≤ u[i]+v[j]+w，且三种价格非负，按塔对实际货量乘加后，
// 总耗电必不超过供方各自上限乘 u、需方各自上限乘 v、全星本货种上限乘 w 三者之和再除以载量与 60。
// 增广仅为寻找较好的价格；返回前从完整费用表重新计算 w，结果不依赖增广流是否完成或唯一。
func droneTransportBound(sources, sinks []localDroneEndpoint, costs []int64, rate, cargo float64, scansLeft *int) float64 {
	rows, cols := len(sources), len(sinks)
	u, v := make([]int64, rows), make([]int64, cols)
	w := slices.Max(costs)
	left, right := make([]float64, rows), make([]float64, cols)
	for i, s := range sources {
		left[i] = min(rate, s.rate)
	}
	for j, d := range sinks {
		right[j] = min(rate, d.rate)
	}
	flow := make([]float64, len(costs))
	prev, from := make([]int, rows), make([]int, cols)
	queue := make([]int, 0, rows)
	for steps, remaining := 1024, rate; steps > 0 && remaining > 0 && w > 0 && *scansLeft >= len(costs); steps-- {
		*scansLeft -= len(costs)
		queue = queue[:0]
		for i, x := range left {
			prev[i] = -2
			if x > 0 {
				prev[i] = -1
				queue = append(queue, i)
			}
		}
		if len(queue) == 0 {
			break
		}
		for j := range from {
			from[j] = -1
		}
		// 从未满的供方沿等价边前进，遇到满额需方沿已有流反向寻找可替换的供方。
		end := -1
		for head := 0; head < len(queue) && end < 0; head++ {
			i := queue[head]
			for j := range sinks {
				if from[j] >= 0 || costs[i*cols+j] != u[i]+v[j]+w {
					continue
				}
				from[j] = i
				if right[j] > 0 {
					end = j
					break
				}
				for k := range sources {
					if prev[k] == -2 && flow[k*cols+j] > 0 {
						prev[k] = j
						queue = append(queue, k)
					}
				}
			}
		}
		if end >= 0 {
			x := min(remaining, right[end])
			for j := end; ; {
				i := from[j]
				j = prev[i]
				if j < 0 {
					x = min(x, left[i])
					break
				}
				x = min(x, flow[i*cols+j])
			}
			remaining -= x
			right[end] -= x
			for j := end; ; {
				i := from[j]
				flow[i*cols+j] += x
				j = prev[i]
				if j < 0 {
					left[i] -= x
					break
				}
				flow[i*cols+j] -= x
			}
			continue
		}
		// 无法再增广时，只降低可达供方到不可达需方间的价格和，直到下一条边取等或总价为零。
		delta := w
		for _, i := range queue {
			for j := range sinks {
				if from[j] < 0 {
					delta = min(delta, u[i]+v[j]+w-costs[i*cols+j])
				}
			}
		}
		if delta <= 0 {
			break
		}
		w -= delta
		for i := range sources {
			if prev[i] == -2 {
				u[i] += delta
			}
		}
		for j := range sinks {
			if from[j] >= 0 {
				v[j] += delta
			}
		}
	}
	w = 0
	for i := range sources {
		for j := range sinks {
			w = max(w, costs[i*cols+j]-u[i]-v[j])
		}
	}
	total := energyUp(rate * float64(w))
	for i, s := range sources {
		total = energyUp(total + energyUp(min(rate, s.rate)*float64(u[i])))
	}
	for j, d := range sinks {
		total = energyUp(total + energyUp(min(rate, d.rate)*float64(v[j])))
	}
	return energyUp(energyUp(total/localEnergyScale/cargo) / 60)
}
