package engine

// 文件职责：分配行星数量、轨道与卫星。使用：按恒星延迟构造。边界：仅维护六个固定槽。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

// planetSlot 职责：缓存行星生成参数。使用：母行星在当前恒星内按索引引用。边界：行星结果不直接暴露缓存。
type planetSlot struct {
	index, orbit, parent                      int // 母行星为负代表直接绕恒星
	seed, info, themeSeed                     int32
	gas                                       bool
	radius, sun                               float32 // 自身轨道半径及与恒星的距离
	incl, long, phase, tilt, rotationPhase    float32
	period, rotation                          float64
	habRoll, typeRoll, pick, algoRoll, mx, my float64 // 宜居、类型、主题、地形和两个插值因子
	flags                                     PlanetSingularity
	theme                                     *themeProto
	algo                                      int
	modX, modY                                float64
	climateKind                               PlanetType // 已推进宜居配额后保留的原始类别
	bias                                      float32
	veinsReady                                bool
	simMask                                   uint16 // 已单独统计的矿种位
	simAll                                    bool   // 全矿模拟完成
	*planetVeins                                     // 仅首次访问矿量时绑定工作区冷数据
}

// planetVeins 职责：集中存放低频大数组。使用：矿量与投影按需访问。边界：由行星的有效位控制复用。
type planetVeins struct {
	params veinParams
	actual [15]ActualVeinView
}

// gasOdds 职责：主序星巨行星概率。使用：按光谱与行星数选行。边界：末行星不会再生成巨行星。
var gasOdds = [10][6]float64{{}, {.2, .2}, {0, .2, .3}, {.18, .18}, {0, .18, .28, .28}, {0, .2, .3, .3}, {0, .22, .31, .31}, {.1, .28, .3, .35}, {.1, .22, .28, .35, .35}, {.1, .2, .25, .3, .32, .35}}

// planetCount 职责：根据主序星光谱选数量和概率。使用：轨道分配前调用。边界：出生星固定四颗。
func (s *starSlot) planetCount(u float64) (int, int) {
	if s.index == 0 {
		return 4, 0
	}
	thresholds := [7][4]float64{{.1, .3, .8, 1}, {.1, .2, .7, .95}, {.4, .9, 1}, {.35, .8, 1}, {.3, .75, 1}, {.3, .75, 1}, {.5, 1}}
	n := [7]int{1, 1, 3, 3, 3, 4, 5}[s.spec]
	for _, limit := range thresholds[s.spec] {
		if u < limit {
			break
		}
		n++
	}
	if n <= 3 {
		return n, [7]int{1, 3, 3, 1, 1}[s.spec]
	}
	return n, [7]int{2, 4, 5, 6, 7, 8, 9}[s.spec]
}

// addPlanet 职责：写入轨道骨架。使用：保留两个行星种子。边界：不产生主题随机数。
func (s *starSlot) addPlanet(o, parent int, gas bool, info, seed int32) {
	p := &s.planets[s.count]
	p.index, p.orbit, p.parent, p.gas, p.info, p.seed = s.count, o, parent, gas, info, seed
	p.theme = nil
	p.radius = 0
	p.flags = 0
	p.simAll, p.simMask, p.veinsReady = false, 0, false
	if parent >= 0 && o > 1 {
		s.planets[parent].flags |= MultipleSatellites
	}
	s.count++
}

// system 职责：生成恒星的行星与卫星索引。使用：数量类规则可直接读取。边界：不依赖其他恒星的宜居配额。
// 逻辑流：抽取系统配置，先分派特殊星型模板，再处理主序星跳轨与连续卫星。
func (w *GalaxyWorkspace) system(i int) *starSlot {
	s := w.star(i)
	if w.systemMask&(1<<i) != 0 {
		return s
	}
	w.systemMask |= 1 << i
	s.count = 0
	s.planets = &w.planetRows[i]
	r := short(s.planetSeed)
	a, b := r.next(), r.next()
	o := 2
	if r.next() > .5 {
		o++
	}
	r.pos = 7
	add := func(o, parent int, gas bool) { s.addPlanet(o, parent, gas, r.seed(), r.seed()) }
	switch s.kind {
	case NeutronStar, BlackHole:
		add(3, -1, false)
	case WhiteDwarf:
		if a < .7 {
			add(3, -1, false)
		} else if b < .3 {
			add(3, -1, false)
			add(4, -1, false)
		} else {
			add(4, -1, true)
			add(1, 0, false)
		}
	case GiantStar:
		switch {
		case a < .3:
			add(o, -1, false)
		case a < .8:
			if b < .25 {
				add(o, -1, false)
				add(o+1, -1, false)
			} else {
				add(3, -1, true)
				add(1, 0, false)
			}
		case b < .15:
			add(o, -1, false)
			add(o+1, -1, false)
			add(o+2, -1, false)
		case b < .75:
			add(o, -1, false)
			add(4, -1, true)
			add(1, 1, false)
		default:
			add(o+1, -1, true)
			add(1, 0, false)
			add(2, 0, false)
		}
	default:
		n, j := s.planetCount(a)
		parent, moon, orbit := -1, 0, 1
		for k := range n {
			info, seed := r.seed(), r.seed()
			g, stop := r.next(), r.next()
			gas := false
			if parent < 0 {
				gas = k < n-1 && g < gasOdds[j][k]
				if gas {
					orbit = max(orbit, 3)
				}
				for {
					if i == 0 && orbit == 3 {
						gas = true
						break
					}
					if 9-orbit <= n-k {
						break
					}
					q := float32(n-k) / float32(9-orbit)
					bias := float32(.15)
					if orbit > 3 {
						bias = .45
					}
					if r.next() < float64(q+(1-q)*bias+.01) {
						break
					}
					orbit++
				}
				s.addPlanet(orbit, -1, gas, info, seed)
			} else {
				moon++
				s.addPlanet(moon, parent, false, info, seed)
			}
			orbit++
			if gas {
				parent, moon = k, 0
			}
			if moon > 0 && stop < .8 {
				parent, moon = -1, 0
			}
		}
	}
	return s
}
