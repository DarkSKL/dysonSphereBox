package engine

// 文件职责：按计划筛选恒星位掩码。使用：同一工作区重复执行。边界：不生成名称，不查询全网格面积。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import (
	"DysonSphereBox/constant/seed"
	"math/bits"
)

// Match 职责：计算单颗种子的命中位图。使用：扫描器每个工作协程复用独立工作区。边界：统计规则命中返回位零。
func (p *Plan) Match(w *GalaxyWorkspace, key int32, d GameDesc) (uint64, error) {
	if w == nil {
		return 0, invalid("INVALID_WORKSPACE", "workspace")
	}
	if err := p.Validate(d); err != nil {
		return 0, err
	}
	if key < 0 || key > seed.MaxSeed {
		return 0, invalid("INVALID_SEED", "seed")
	}
	if p.code[0].op == opBirth {
		return 1, nil
	}
	w.raw.wasm = p.wasm
	w.reset(key, d)
	all := uint64(1)<<d.StarCount - 1
	return p.eval(w, 0, all), nil
}

// Indexes 职责：按升序展开位图。使用：仅命中投影时调用。边界：空位图返回空数组。
func Indexes(mask uint64) []int {
	out := make([]int, 0, bits.OnesCount64(mask))
	for mask != 0 {
		out = append(out, bits.TrailingZeros64(mask))
		mask &= mask - 1
	}
	return out
}

// eval 职责：递归执行扁平指令。使用：仅访问尚未决定的恒星。边界：计数规则在上下界已决定时返回。
// 逻辑流：逻辑组收窄待选位图，统计组在每颗星后重新检查剩余上界，叶子按低位顺序执行。
func (p *Plan) eval(w *GalaxyWorkspace, index int, mask uint64) uint64 {
	n := &p.code[index]
	switch n.op {
	case opAnd:
		for i := n.first; i < n.end && mask != 0; i++ {
			mask &= p.eval(w, i, mask)
		}
		return mask
	case opOr:
		pending := mask
		for i := n.first; i < n.end && pending != 0; i++ {
			pending &^= p.eval(w, i, pending)
		}
		return mask ^ pending
	case opCompositeAnd, opCompositeOr:
		for i := n.first; i < n.end; i++ {
			v := p.eval(w, i, mask)
			if (v != 0) == (n.op == opCompositeOr) {
				return v
			}
		}
		if n.op == opCompositeAnd {
			return 1
		}
		return 0
	case opComposite:
		count := 0
		for {
			if yes, known := n.cond.decide(float64(count), float64(count+bits.OnesCount64(mask))); known {
				if yes {
					return 1
				}
				return 0
			}
			if p.eval(w, n.first, mask&-mask) != 0 {
				count++
			}
			mask &= mask - 1
		}
	case opBirth:
		return mask & 1
	case opStarType:
		var chosen uint64
		for types := n.mask; types != 0; types &= types - 1 {
			chosen |= w.kindMasks[bits.TrailingZeros8(types)]
		}
		return chosen & mask
	}
	var out uint64
	for mask != 0 {
		i := bits.TrailingZeros64(mask)
		if n.test(w, i) {
			out |= 1 << i
		}
		mask &= mask - 1
	}
	return out
}

// test 职责：计算一个恒星谓词。使用：按规则代价按需展开数据。边界：不依赖前序条件已执行。
func (n *instruction) test(w *GalaxyWorkspace, i int) bool {
	switch n.op {
	case opSpectr:
		return n.mask&(1<<w.star(i).spec) != 0
	case opLuminosity:
		return n.cond.match(float64(w.luminosity(w.star(i))))
	case opDysonRadius:
		return n.cond.match(float64(w.dysonRadius(w.star(i))))
	case opHiveCount:
		s := w.star(i)
		w.hiveCounts(s, n.flag)
		if n.flag {
			return n.cond.match(float64(s.initialHive))
		}
		return n.cond.match(float64(s.maxHive))
	case opBirthDistance:
		return n.cond.match(dist2(w.position(i), [3]float64{}))
	case opXDistance:
		w.positions()
		x := w.poses[i*4]
		for j := w.desc.StarCount - 1; j >= 0 && w.starKind[j] >= NeutronStar; j-- {
			if n.cond.match(dist2(x, w.poses[j*4])) != n.flag {
				return !n.flag
			}
		}
		return n.flag
	case opSpectrDistance:
		w.positions()
		x := w.poses[i*4]
		count, found := 0, false
		for j := range w.desc.StarCount {
			if n.mask&(1<<w.star(j).spec) == 0 {
				continue
			}
			found = true
			if i != j && n.distance.match(dist2(x, w.poses[j*4])) {
				count++
			}
		}
		return found && n.cond.match(float64(count))
	case opThemeId:
		return (w.themedStar(i).themes&n.themes != 0) != n.flag
	case opOceanType:
		return w.themedStar(i).oceans&n.mask != 0
	case opVeinAmount:
		return n.veinMatch(w, i)
	}
	s := w.system(i)
	if n.stage == 3 {
		w.themedStar(i)
	} else if n.op == opPlanetInDysonCount {
		w.dysonRadius(s)
		w.orbitsForScan(s)
	}
	var total float32
	for j := range s.count {
		q := &s.planets[j]
		var hit bool
		switch n.op {
		case opPlanetCount:
			hit = !n.flag || !q.gas
		case opSatelliteCount:
			hit = q.parent >= 0
		case opTidalLockCount:
			if w.orbitScanMask&(1<<i) != 0 {
				hit = q.flags&TidalLocked != 0
			} else {
				hit = q.tidalLockedOnly()
			}
		case opPlanetInDysonCount:
			hit = (n.flag || !q.gas) && q.sun*40000 < float32(s.dyson)
		case opGasCount:
			hit = q.gas && (!n.filtered || (q.theme.temperature < 0) == n.flag)
		case opGasRate:
			if q.gas {
				for _, g := range w.gases(s, q) {
					if g.GasType == n.gas {
						total += g.Rate
					}
				}
			}
		}
		if hit {
			total++
		}
	}
	return n.cond.match(float64(total))
}

// veinMatch 职责：对矿量进行逐行星安全短路。使用：仅模拟仍可能影响结果的行星。边界：使用整数累加后再按协议转单精度。
func (n *instruction) veinMatch(w *GalaxyWorkspace, i int) bool {
	k := n.vein
	if k == VeinMag && w.starKind[i] < NeutronStar {
		return n.cond.match(0)
	}
	s := w.themedStar(i)
	var caps [6]int64
	var sum, remaining int64
	var avg float32
	for j := range s.count {
		p := &s.planets[j]
		if p.gas || (k <= VeinOil && p.theme.spots[k] == 0 && !(p.theme.distribute == themeBirth && k <= VeinCopper)) {
			continue
		}
		v := w.veins(s, p)
		if n.stage == 4 {
			e := v.estimate(k)
			avg += float32(e.MinPatch+e.MaxPatch) * float32(e.MinGroup+e.MaxGroup) * float32(e.MinAmount+e.MaxAmount) / 8
		} else if p.simAll || p.simMask&(1<<k) != 0 {
			sum += p.actual[k].Amount
		} else {
			caps[j] = v.upperBound(k)
			remaining += caps[j]
		}
	}
	if n.stage == 4 {
		return n.cond.match(float64(avg))
	}
	for j, cap := range caps {
		if cap == 0 {
			continue
		}
		if match, known := n.cond.decide(float64(float32(sum)), float64(float32(sum+remaining))); known {
			return match
		}
		p := &s.planets[j]
		w.simulateTarget(s, p, k)
		sum += p.actual[k].Amount
		remaining -= cap
	}
	return n.cond.match(float64(float32(sum)))
}
