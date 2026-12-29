package engine

// 文件职责：模拟地形上的有效矿群和节点。使用：精确规则和详情使用。边界：同一行星只模拟一次。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import (
	"DysonSphereBox/constant/seed"
	"math"
)

// spacing 职责：矿脉节点间距。使用：单位球面位移。边界：保留单精度除法。
const spacing = float32(2.1) / 200

// cluster 职责：记录候选矿群。使用：通过地形与间距检查后入列。边界：仅出生矿群覆盖密度。
type cluster struct {
	k     VeinType
	pt    vec
	birth bool
}

// allowed 职责：判断地形能否放置矿群中心。使用：传入单位向量。边界：特殊主题的高度区间不同。
func (d *planetRawData) allowed(id int, k VeinType, v vec) bool {
	// 二号地形下界为 200.025，八号为 200.1。厘米截断后仍至少高于半径两厘米，
	// 大于二十五个非负权重累加的最坏舍入误差。油井另有高度限制。
	if (id == 2 || id == 8) && k != VeinOil {
		return true
	}
	if id == 7 {
		return k != VeinBamboo || d.query(v) <= 196
	}
	h := d.query(v)
	if h < 200 {
		return false
	}
	if k == VeinOil {
		return h >= 200.5
	}
	if id == 11 || id == 13 {
		if k == VeinIron || k == VeinCopper {
			return h <= 200.7
		}
		if k == VeinSilicium || k == VeinTitanium {
			return (h > 200.7) == (id == 11)
		}
	}
	return id != 12 || k != VeinFireice || h >= 201.2
}

// simulate 职责：完整模拟一颗行星。使用：单星系和全量对照。边界：已做部分矿种时重算，避免重复累加。
func (w *GalaxyWorkspace) simulate(s *starSlot, p *planetSlot) {
	w.simulateTarget(s, p, VeinNone)
}

// simulateTarget 职责：单独生成指定矿种并缓存。使用：逐行星精确筛选。边界：零号表示完整模拟，只有已确认的矿种可复用。
func (w *GalaxyWorkspace) simulateTarget(s *starSlot, p *planetSlot, target VeinType) {
	if p.gas || p.simAll || p.simMask&(1<<target) != 0 {
		return
	}
	v := w.veins(s, p)
	if v.birth {
		w.orbitsFull(s)
	}
	w.raw.simulatePrepared(s, p, target)
}

// simulatePrepared 职责：在准备好的轨道和矿群参数上分派节点模拟。使用：工作区或独立视图协程。边界：只写本行星和私有地形缓存。
// 逻辑流：全部矿群中心按原序生成，出生铁铜独立于排序，普通矿群超出目标后终止，其他矿种只推进随机流。
func (d *planetRawData) simulatePrepared(s *starSlot, p *planetSlot, target VeinType) {
	v := &p.params
	if target == VeinNone {
		clear(p.actual[:])
		p.simAll = true
	} else {
		p.actual[target] = ActualVeinView{}
		p.simMask |= 1 << target
		if v.spots[target] == 0 && !(v.birth && (target == VeinIron || target == VeinCopper)) {
			return
		}
	}
	r := newRand(v.layoutSeed)
	if (p.algo != 2 && p.algo != 8) || v.spots[VeinOil] != 0 || p.theme.WaterItemID != 0 || v.birth {
		d.prepare(p)
	}
	var clusters [512]cluster
	var origin vec
	n := 0
	if v.birth {
		bias, a, b := d.birthPoints(s, p)
		origin = bias
		clusters[0] = cluster{VeinIron, a, true}
		clusters[1] = cluster{VeinCopper, b, true}
		n = 2
	} else {
		origin = vec{r.signed(), float32(r.next() - .5), r.signed()}.unit().mul(float32(r.next()*.4 + .2))
	}
	for k := VeinIron; k <= VeinMag && n < len(clusters); k++ {
		count := v.spots[k]
		if count > 1 {
			count += r.n(3) - 1
		}
		limit := float64(spacing) * float64(spacing) * 196
		if k == VeinOil {
			limit = float64(spacing) * float64(spacing) * 100
		}
		for j := 0; j < count && n < len(clusters); j++ {
		retry:
			for range 200 {
				pt := vec{r.signed(), r.signed(), r.signed()}
				if k != VeinOil {
					pt = pt.add(origin)
				}
				pt = pt.unit()
				for i := range n {
					if float64(clusters[i].pt.sub(pt).sq()) < limit {
						continue retry
					}
				}
				if d.allowed(p.algo, k, pt) {
					clusters[n] = cluster{k, pt, false}
					n++
					break
				}
			}
		}
	}
	for _, c := range clusters[:n] {
		if target != VeinNone && c.k > target && !c.birth {
			break
		}
		d.placeNodes(&r, p, c, target == VeinNone || target == c.k)
	}
	// 旧包以 i32 逐行星累加并丢弃非正结果。仅兼容口径模拟该溢出，原生始终用 int64。
	if d.wasm {
		for k := range p.actual {
			if target != VeinNone && VeinType(k) != target {
				continue
			}
			v := &p.actual[k]
			v.Amount = int64(int32(v.Amount))
			if v.Amount <= 0 {
				*v = ActualVeinView{}
			}
		}
	}
}

// node 职责：平面节点位置。使用：矿群内扩散。边界：只在单群内有效。
type node struct{ x, y float32 }

// expand 职责：扩散矿群节点。使用：最多二十轮。边界：只从本轮开始时已有的节点扩散。
func expand(r *DotNet35Random, nodes *[64]node, target int) int {
	n := 1
	for step := 0; step < 20 && n < target; step++ {
	next:
		for _, p := range nodes[:n] {
			if p.x*p.x+p.y*p.y > 36 {
				continue
			}
			t := r.next() * math.Pi * 2
			s, c := math.Sincos(t)
			x, y := float32(c)+p.x*.2, float32(s)+p.y*.2
			m := sqrt32(x*x + y*y)
			if m > 1e-10 {
				x /= m
				y /= m
			} else {
				x, y = 0, 0
			}
			x += p.x
			y += p.y
			for _, q := range nodes[:n] {
				dx, dy := x-q.x, y-q.y
				if dx*dx+dy*dy < .85 {
					continue next
				}
			}
			nodes[n] = node{x, y}
			n++
			if n >= target {
				break
			}
		}
	}
	return n
}

// placeNodes 职责：投影并过滤水下节点。使用：完成单个矿群的统计。边界：含有效节点才计入矿群。
func (d *planetRawData) placeNodes(r *DotNet35Random, p *planetSlot, c cluster, collect bool) {
	k := c.k
	v := &p.params
	density := v.opacity[k]
	target := 1
	if c.birth {
		r.next()
		target = 6
		density = .2
	} else if k == VeinOil {
		r.next()
	} else {
		target = int(round32(v.counts[k] * float32(20+r.n(5))))
	}
	var nodes [64]node
	n := expand(r, &nodes, target)
	lo, hi := v.bounds(k, density)
	if !collect {
		// 每个节点恰好抽取一次储量，单选区间例外。水下判定、吸附与储量换算都不使用随机数。
		if hi > lo {
			for range n {
				r.step()
			}
		}
		return
	}
	out := &p.actual[k]
	prev := out.PatchCount
	wet := p.algo != 7 && p.theme.WaterItemID != 0
	var normal, x, y vec
	if wet {
		normal = c.pt.unit()
		x, y = normal.axes()
	}
	for _, pt := range nodes[:n] {
		amount := v.amount(k, lo+r.n(hi-lo+1))
		if wet {
			dir := normal.add(x.mul(pt.x).add(y.mul(pt.y)).mul(spacing))
			if k == VeinOil {
				dir = snap(dir)
			}
			if d.query(dir.unit()) < 200 {
				continue
			}
		}
		out.PatchCount++
		out.Amount += int64(amount)
	}
	if out.PatchCount > prev {
		out.VeinType = k
		out.GroupCount++
		if k == VeinOil {
			out.OilRate = float64(out.Amount) * seed.OilRate
		}
	}
}
