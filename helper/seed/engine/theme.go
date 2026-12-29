package engine

// 文件职责：分配主题、海洋和气体。使用：星系内按索引推进宜居计数。边界：仅零宜居带致密星可独立跳过前序恒星。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import (
	"math"
	"math/bits"
)

// advanceClimate 职责：仅重放宜居配额并缓存初步气候。使用：跳过的前序恒星在再次访问时复用。边界：不选择最终主题。
func (w *GalaxyWorkspace) advanceClimate(i int) {
	bit := uint64(1) << i
	if w.habMask&bit != 0 {
		return
	}
	s := w.system(i)
	w.orbitsForScan(s)
	for j := range s.count {
		p := &s.planets[j]
		if p.gas {
			p.climateKind, p.bias = PlanetGas, 0
		} else {
			p.climateKind, p.bias = w.climate(s, p)
		}
	}
	w.habMask |= bit
}

// themedStar 职责：延迟选择实际查询恒星的主题。使用：海洋、气体和矿量查询。边界：白矮星仍按序推进宜居配额。
// 逻辑流：先判定零宜居带特例或推进气候水位，再仅对目标恒星依次去重选取主题与地形。
func (w *GalaxyWorkspace) themedStar(i int) *starSlot {
	bit := uint64(1) << i
	s := &w.stars[i]
	if w.themeMask&bit != 0 {
		return s
	}
	if w.starKind[i] >= NeutronStar {
		// 宜居半径为零时偏差恒为 1000，阈值下界为 1.1^0.8，大于任意宜居抽样。
		w.advanceClimate(i)
	} else {
		for w.themed <= i {
			w.advanceClimate(w.themed)
			w.themed++
		}
	}
	s.themes, s.oceans = 0, 0
	for j := range s.count {
		p := &s.planets[j]
		t := s.pickTheme(p.climateKind, p.bias, p.pick)
		p.theme = t
		s.themes |= 1 << (t.ID - 1)
		s.oceans |= oceanBit(t.WaterItemID)
		p.algo = 0
		if len(t.algos) == 1 {
			p.algo = t.algos[0]
		} else if len(t.algos) > 1 {
			p.algo = t.algos[int(p.algoRoll*float64(len(t.algos)))%len(t.algos)]
		}
		p.modX = t.modX[0] + p.mx*(t.modX[1]-t.modX[0])
		p.modY = t.modY[0] + p.my*(t.modY[1]-t.modY[0])
	}
	w.themeMask |= bit
	return s
}

// climate 职责：根据日照分配宜居行星。使用：选主题前调用。边界：出生卫星强制为海洋。
func (w *GalaxyWorkspace) climate(s *starSlot, p *planetSlot) (PlanetType, float32) {
	if p.gas {
		return PlanetGas, 0
	}
	f := float32(1000)
	bias := float32(1000)
	if s.hab > 0 {
		f = p.sun / s.hab
		bias = abs32(ln32(f))
	}
	temp := float32(1.2/(float64(f)+.2) - 1)
	if s.index == 0 {
		if p.orbit == 1 && p.parent >= 0 {
			w.habitable++
			return PlanetOcean, temp
		}
	} else if s.hab > 0 {
		n := w.desc.StarCount
		q := float32(max(11, int(math.Ceil(float64(float32(n)*.29))))-w.habitable) / float32(n-s.index)
		prob := clamp(q+(.35-q)*.5, .08, .8)
		ratio := clamp(bias*(clamp(sqrt32(s.hab), 1, 2)-.04)/prob, 0, 1.1)
		if ratio < 1 && p.habRoll > float64(pow32(ratio, prob*10)) {
			w.habitable++
			return PlanetOcean, temp
		}
	}
	if f < 5./6 && p.typeRoll >= max(float64(f)*2.5-.85, .15) {
		return PlanetVocano, temp
	}
	if f >= 1.2 && p.typeRoll >= .9/float64(f)-.1 {
		return PlanetIce, temp
	}
	return PlanetDesert, temp
}

// themeBucket 职责：按相同温度合并候选主题。使用：位图批量过滤。边界：位序与主题表顺序一致。
type themeBucket struct {
	temp float32
	mask uint32
}

// themeGroups 职责：区分出生与普通恒星的主题分布。使用：包初始化一次后只读。边界：每个类别至多五种温度。
var themeGroups, desertFallback = groupThemes()

// groupThemes 职责：从静态主题表生成分组。使用：选择主题前预处理。边界：出生海洋固定使用出生主题，不重复进行温度匹配。
func groupThemes() (groups [2][6][]themeBucket, deserts uint32) {
	for i := range themes {
		t := &themes[i]
		bit := uint32(1) << i
		if t.kind == PlanetDesert {
			deserts |= bit
		}
		for birth := range 2 {
			if birth == 1 && t.kind == PlanetOcean {
				if t.distribute != themeBirth {
					continue
				}
			} else if t.distribute != themeDefault && (birth == 1 || t.distribute != themeInterstellar) {
				continue
			}
			list := groups[birth][t.kind]
			j := 0
			for j < len(list) && list[j].temp != t.temperature {
				j++
			}
			if j == len(list) {
				list = append(list, themeBucket{temp: t.temperature})
			}
			list[j].mask |= bit
			groups[birth][t.kind] = list
		}
	}
	return
}

// pickTheme 职责：按温度和已使用主题筛选候选位图。使用：按原顺序选第几项。边界：没有候选时先尝试未用荒漠，再回退全部荒漠。
func (s *starSlot) pickTheme(kind PlanetType, bias float32, u float64) *themeProto {
	birth := 0
	if s.index == 0 {
		birth = 1
	}
	var candidates uint32
	for _, g := range themeGroups[birth][kind] {
		if kind == PlanetDesert && abs32(g.temp) < .5 {
			if float64(abs32(bias)) >= float64(abs32(g.temp))+.1 {
				continue
			}
		} else if float64(g.temp)*float64(bias) < -.1 {
			continue
		}
		candidates |= g.mask
	}
	candidates &^= s.themes
	if candidates == 0 {
		candidates = desertFallback &^ s.themes
		if candidates == 0 {
			candidates = desertFallback
		}
	}
	n := bits.OnesCount32(candidates)
	k := int(u * float64(n))
	if k == n {
		k = 0
	}
	for range k {
		candidates &= candidates - 1
	}
	return &themes[bits.TrailingZeros32(candidates)]
}

// oceanBit 职责：将海洋物品映射为掩码。使用：规则与主题共用。边界：未知编号不置位。
func oceanBit(id OceanItemID) uint8 {
	switch id {
	case OceanNone:
		return 1
	case OceanIce:
		return 2
	case OceanLava:
		return 4
	case OceanWater:
		return 8
	case OceanSulfur:
		return 16
	}
	return 0
}

// gases 职责：生成气体速率。使用：扫描及查看共用。边界：仅气态行星有产出。
func (w *GalaxyWorkspace) gases(s *starSlot, p *planetSlot) (out [2]GasView) {
	if !p.gas {
		return
	}
	r := short(p.themeSeed)
	f := float32(1)
	if w.desc.ResourceMultiplier == .1 {
		f = .8
	}
	c := pow32(w.resource(s), .3)
	for i, item := range p.theme.items {
		out[i] = GasView{item, p.theme.speeds[i] * (r.f32()*21/110 + 10./11) * f * c}
	}
	return
}
