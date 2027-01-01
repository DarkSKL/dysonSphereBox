package engine

// 文件职责：计算矿群参数、估算区间和保守上界。使用：规则预筛及单星系对照。边界：估算数据独立于模拟结果。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

// veinParams 职责：保存矿脉的共同生成参数。使用：估算和实际模拟复用。边界：按矿物编号直接索引。
type veinParams struct {
	birth                 bool
	birthSeed, layoutSeed int32
	spots                 [15]int
	counts, opacity       [15]float32
	coef, mult            float32
}

// veins 职责：生成基础矿群和特殊矿物。使用：非气态行星首次查询时调用。边界：只消耗行星随机流。
// 逻辑流：复制主题参数，加入致密星特有矿，抽取稀有矿，修正贫瘠模式与出生系数。
func (w *GalaxyWorkspace) veins(s *starSlot, p *planetSlot) *veinParams {
	if p.veinsReady {
		return &p.params
	}
	p.planetVeins = &w.veinsByStar[s.index][p.index]
	v := &p.params
	t := p.theme
	r := short(p.seed)
	r.pos = 4
	p.veinsReady = true
	v.birth = t.distribute == themeBirth
	v.birthSeed = r.seed()
	v.layoutSeed = r.seed()
	v.spots, v.counts, v.opacity = t.spots, t.counts, t.opacity
	more := func(chance float64) int {
		for i := range 11 {
			if r.next() >= chance {
				return i
			}
		}
		return 11
	}
	factor := [5]float32{1, 2.5, 3.5, 4.5, 5}[s.kind]
	switch s.kind {
	case MainSeqStar:
		factor = [8]float32{2.5, 1, .7, .6, 1, .4, 1.6, 1}[s.spec]
	case WhiteDwarf:
		for _, i := range [...]int{9, 10, 12} {
			base, chance, opacity := 2, .45, float32(1)
			if i == 12 {
				base, chance, opacity = 1, .5, .3
			}
			v.spots[i] += base + more(chance)
			v.counts[i] = .7
			v.opacity[i] = opacity
		}
	case NeutronStar, BlackHole:
		v.spots[14] += 1 + more(.65)
		v.counts[14], v.opacity[14] = .7, .3
	}
	offset := 0
	if s.index != 0 {
		offset = 1
	}
	for j, k := range t.rare {
		chance := 1 - pow32(1-t.settings[j*4+offset], factor)
		if r.next() < float64(chance) {
			v.spots[k] += 1 + more(float64(t.settings[j*4+2]))
			v.counts[k] = 1 - pow32(1-t.settings[j*4+3], factor)
			v.opacity[k] = v.counts[k]
		}
	}
	v.coef = w.resource(s)
	v.mult = float32(w.desc.ResourceMultiplier)
	if v.birth {
		v.coef *= 2. / 3
	} else if v.mult == .1 {
		if v.coef > 1 {
			v.coef = pow32(v.coef, .8)
		}
		v.coef *= .7
	}
	return v
}

// bounds 职责：计算单节点原始抽样范围。使用：估算与模拟严格共用。边界：原油对资源系数开方。
func (v *veinParams) bounds(k VeinType, density float32) (int, int) {
	c := v.coef
	if k == VeinOil {
		c = sqrt32(c)
	}
	base := max(20, int(round32(density*100000*c)))
	delta := 15000
	if base < 16000 {
		delta = int(float32(base) * (15. / 16))
	}
	return base - delta, base + delta
}

// amount 职责：计算倍率后的节点储量。使用：先放大再应用倍率并分别舍入。边界：无限矿按节点计，油井至少为一。
func (v *veinParams) amount(k VeinType, n int) int {
	m := v.mult
	if k == VeinOil {
		if m == .1 {
			m = .5
		} else {
			m = 1
		}
	} else if m == 100 {
		return 1
	}
	return max(1, int(round32(round32(float32(n)*1.1)*m)))
}

// estimate 职责：还原矿脉区间。使用：详情与估算规则使用。边界：零矿群返回空值。
func (v *veinParams) estimate(k VeinType) VeinView {
	n := v.spots[k]
	if n == 0 {
		return VeinView{}
	}
	lo, hi := v.bounds(k, v.opacity[k])
	e := VeinView{VeinType: k, MinGroup: n - 1, MaxGroup: n + 1, MinPatch: int(round32(v.counts[k] * 20)), MaxPatch: int(round32(v.counts[k] * 24)), MinAmount: v.amount(k, lo), MaxAmount: v.amount(k, hi)}
	if k == VeinOil {
		e.MinPatch, e.MaxPatch = 1, 1
	}
	e.MinTotal = int64(e.MinGroup*e.MinPatch) * int64(e.MinAmount)
	e.MaxTotal = int64(e.MaxGroup*e.MaxPatch) * int64(e.MaxAmount)
	e.AvgTotal = float64((e.MinPatch+e.MaxPatch)*(e.MinGroup+e.MaxGroup)) * float64(e.MinAmount+e.MaxAmount) / 8
	return e
}

// upperBound 职责：给出单行星安全储量上界。使用：精确规则提前排除不可能命中。边界：不能以显示区间替代出生矿或最小节点。
// 逻辑流：普通矿群数只有基数大于一才会浮动，单群至少生成中心节点，另计出生铁铜各六个低密度节点。石和煤没有额外布点。
func (v *veinParams) upperBound(k VeinType) int64 {
	var sum int64
	if n := v.spots[k]; n > 0 {
		if n > 1 {
			n++
		}
		count := max(1, int(round32(v.counts[k]*24)))
		if k == VeinOil {
			count = 1
		}
		_, hi := v.bounds(k, v.opacity[k])
		sum = int64(n*count) * int64(v.amount(k, hi))
	}
	if v.birth && (k == VeinIron || k == VeinCopper) {
		_, hi := v.bounds(k, .2)
		sum += 6 * int64(v.amount(k, hi))
	}
	return sum
}
