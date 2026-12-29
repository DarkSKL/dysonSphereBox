package engine

// 文件职责：生成独立的单星系视图。使用：详情接口按需请求地形统计。边界：扫描不访问投影层。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import "DysonSphereBox/constant/seed"

// ViewOptions 职责：控制耗时的附加投影。使用：查看星系时指定。边界：零值跳过全网格扫描。
type ViewOptions struct {
	// WASMCompatible 复现旧版运行库的资源幂、网格舍入与单星球矿量溢出，默认采用上游原生口径。
	WASMCompatible bool `json:"wasmCompatible"`
	// LandPercent 为真时展开所有有海洋行星的高度网格。
	LandPercent bool `json:"landPercent"`
}

// GenerateGalaxy 职责：生成完整星系视图。使用：传入种子、参数、资源模式与可选地形开关。边界：输入不合法时返回结构化错误。
// 逻辑流：校验参数，按序生成主题、名称与估算值，并行模拟，按原索引叠加资源。
func GenerateGalaxy(key int32, d GameDesc, mode ResourceMode, opts ...ViewOptions) (*GalaxyView, error) {
	if err := d.Validate(); err != nil {
		return nil, err
	}
	if key < 0 || key > seed.MaxSeed {
		return nil, invalid("INVALID_SEED", "seed")
	}
	if mode != ResourceActual && mode != ResourceEstimate {
		return nil, invalid("INVALID_PARAMS", "resourceMode")
	}
	if len(opts) > 1 {
		return nil, invalid("INVALID_PARAMS", "options")
	}
	w := viewPool.Get().(*GalaxyWorkspace)
	defer viewPool.Put(w)
	w.raw.wasm = len(opts) > 0 && opts[0].WASMCompatible
	w.reset(key, d)
	g := &GalaxyView{
		WASMCompatible: w.raw.wasm,
		Seed:           key,
		Params:         d,
		EngineVersion:  seed.EngineVersion,
		RuleVersion:    seed.RuleVersion,
		ResourceMode:   mode,
		Stars:          make([]StarView, d.StarCount),
	}
	actual := mode == ResourceActual
	land := len(opts) > 0 && opts[0].LandPercent
	for i := range d.StarCount {
		s := w.themedStar(i)
		w.orbitsFull(s)
		w.luminosity(s)
		w.dysonRadius(s)
		w.hiveCounts(s, true)
		v := &g.Stars[i]
		*v = StarView{
			Index:            i,
			Name:             s.starName(g.Stars[:i]),
			Position:         w.position(i),
			Mass:             s.mass,
			Lifetime:         s.lifetime(),
			Age:              s.age,
			Temperature:      s.temp,
			Type:             s.kind,
			Spectr:           s.spec,
			Luminosity:       s.lum,
			Radius:           s.radius,
			DysonRadius:      s.dyson,
			Color:            s.color,
			InitialHiveCount: s.initialHive,
			MaxHiveCount:     s.maxHive,
			Planets:          make([]PlanetView, s.count),
		}
		for j := range s.count {
			v.Planets[j] = w.planetView(s, &s.planets[j], false, false)
		}
	}
	if actual || land {
		w.simulateView(g, actual, land)
	}
	var total resources
	for i := range g.Stars {
		v := &g.Stars[i]
		var local resources
		for j := range v.Planets {
			local.add(&v.Planets[j])
			total.add(&v.Planets[j])
		}
		v.Resources, v.ActualResources = local.collect()
	}
	g.Totals, g.ActualTotals = total.collect()
	return g, nil
}

// planetView 职责：生成独立行星投影。使用：单星系逐行星调用。边界：请求面积时必须在切换下一颗行星前读取地形。
func (w *GalaxyWorkspace) planetView(s *starSlot, p *planetSlot, actual, land bool) PlanetView {
	w.orbitsFull(s)
	l := pow32(s.light/(p.sun+.01), .6)
	if l > 1 {
		for range 3 {
			l = ln32(l) + 1
		}
	}
	q := PlanetView{
		Index:            p.index,
		OrbitIndex:       p.orbit,
		OrbitRadius:      p.radius,
		OrbitInclination: p.incl,
		OrbitLongitude:   p.long,
		OrbitalPeriod:    p.period,
		OrbitPhase:       p.phase,
		Obliquity:        p.tilt,
		RotationPeriod:   p.rotation,
		RotationPhase:    p.rotationPhase,
		Type:             p.theme.kind,
		Luminosity:       round32(l*100) / 100,
		Theme:            p.theme.ThemeView,
		Singularity:      p.flags,
		Singularities:    []string{},
		Gases:            []GasView{},
		Veins:            []VeinView{},
	}
	if p.parent >= 0 {
		q.OrbitAround = new(int)
		*q.OrbitAround = p.parent
	}
	for i, label := range [...]string{"TidalLocked", "TidalLocked2", "TidalLocked4", "LaySide", "ClockwiseRotate", "MultipleSatellites"} {
		if p.flags&(1<<i) != 0 {
			q.Singularities = append(q.Singularities, label)
		}
	}
	if p.gas {
		g := w.gases(s, p)
		q.Gases = g[:len(p.theme.items)]
	} else {
		v := w.veins(s, p)
		if actual {
			w.simulate(s, p)
		}
		q.Veins = make([]VeinView, 0, 8)
		if actual {
			q.ActualVeins = p.actualView(8)
		}
		for k := VeinIron; k <= VeinMag; k++ {
			if v.spots[k] > 0 {
				q.Veins = append(q.Veins, v.estimate(k))
			}
		}
	}
	if land {
		percent := w.raw.landPercent(p)
		q.LandPercent = &percent
	}
	return q
}

// resources 职责：按矿物编号累加投影。使用：恒星和星系共用。边界：实际值使用整数避免逐项舍入。
type resources struct {
	est    [15]VeinSummary
	actual [15]ActualVeinView
}

// add 职责：叠加单行星矿量。使用：投影后调用。边界：气态行星没有固体矿脉。
func (r *resources) add(p *PlanetView) {
	for _, e := range p.Veins {
		v := &r.est[e.VeinType]
		v.VeinType = e.VeinType
		v.Min += e.MinTotal
		v.Max += e.MaxTotal
		v.Avg += e.AvgTotal
	}
	for _, e := range p.ActualVeins {
		v := &r.actual[e.VeinType]
		v.VeinType = e.VeinType
		v.Amount += e.Amount
		v.GroupCount += e.GroupCount
		v.PatchCount += e.PatchCount
	}
}

// collect 职责：投影聚合结果。使用：所有行星累加完成后调用。边界：原油按总量一次换算。
func (r *resources) collect() ([]VeinSummary, []ActualVeinView) {
	est := make([]VeinSummary, 0, 14)
	var actual []ActualVeinView
	for k := VeinIron; k <= VeinMag; k++ {
		if r.est[k].VeinType != 0 {
			est = append(est, r.est[k])
		}
		if v := r.actual[k]; v.Amount > 0 {
			if k == VeinOil {
				v.OilRate = float64(v.Amount) * seed.OilRate
			}
			if actual == nil {
				actual = make([]ActualVeinView, 0, 14)
			}
			actual = append(actual, v)
		}
	}
	return est, actual
}

// ComputeStarLandPercents 职责：仅对目标恒星的行星展开适建网格。使用：检验台按零基恒星索引调用。边界：只重放前序宜居配额，不模拟矿量。
func ComputeStarLandPercents(key int32, d GameDesc, starIndex int, opts ...ViewOptions) ([]float64, error) {
	if err := d.Validate(); err != nil {
		return nil, err
	}
	if key < 0 || key > seed.MaxSeed {
		return nil, invalid("INVALID_SEED", "seed")
	}
	if starIndex < 0 || starIndex >= d.StarCount {
		return nil, invalid("INVALID_PARAMS", "starIndex")
	}
	if len(opts) > 1 {
		return nil, invalid("INVALID_PARAMS", "options")
	}
	w := viewPool.Get().(*GalaxyWorkspace)
	defer viewPool.Put(w)
	w.raw.wasm = len(opts) > 0 && opts[0].WASMCompatible
	w.reset(key, d)
	s := w.themedStar(starIndex)
	return w.landForStar(s), nil
}

// MatchedStars 职责：投影有序命中恒星的物理与估算资源摘要。使用：MCP 只展示保留的候选。边界：为保证名称去重和宜居配额一致，只重放必要的前缀，不创建其他行星视图或地形。
func MatchedStars(key int32, d GameDesc, indexes []int) ([]StarView, error) {
	if err := d.Validate(); err != nil {
		return nil, err
	}
	if key < 0 || key > seed.MaxSeed {
		return nil, invalid("INVALID_SEED", "seed")
	}
	w := viewPool.Get().(*GalaxyWorkspace)
	defer viewPool.Put(w)
	w.raw.wasm = false
	w.reset(key, d)
	var prev [64]StarView
	out := make([]StarView, 0, len(indexes))
	first := 0
	for _, i := range indexes {
		if i < first || i >= d.StarCount {
			return nil, invalid("INVALID_PARAMS", "indexes")
		}
		for j := first; j <= i; j++ {
			s := w.star(j)
			prev[j].Name = s.starName(prev[:j])
		}
		first = i + 1
		s := w.themedStar(i)
		w.orbitsFull(s)
		w.luminosity(s)
		w.dysonRadius(s)
		v := StarView{Index: i, Name: prev[i].Name, Type: s.kind, Spectr: s.spec, Mass: s.mass, Temperature: s.temp, Luminosity: s.lum, DysonRadius: s.dyson, Planets: make([]PlanetView, s.count)}
		var total resources
		for j := range s.count {
			v.Planets[j] = w.planetView(s, &s.planets[j], false, false)
			total.add(&v.Planets[j])
		}
		v.Resources, _ = total.collect()
		out = append(out, v)
	}
	return out, nil
}
