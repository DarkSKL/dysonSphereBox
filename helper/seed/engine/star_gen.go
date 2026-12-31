package engine

// 文件职责：推导恒星质量、光谱和半径。使用：规则和单星系查看共用。边界：不提前计算名称、巢穴或寿命。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import "math"

// starSlot 职责：保存恒星延迟状态。使用：由工作区按索引访问。边界：复位后仅骨架字段有效。
type starSlot struct {
	index                          int
	nameSeed, planetSeed, hiveSeed int32
	kind                           StarType
	spec                           SpectrType
	baseMass, age, mass, temp      float32
	color, lum, radius             float32
	light, hab, scale, coef        float32
	t, lf                          float32 // 亮度幂的底数与修正系数
	n1, n2, class                  float32 // 保留轨道和半径所需的舍入参数
	re, lifeFactor                 float64
	dyson, initialHive, maxHive    int
	count                          int
	planets                        *[6]planetSlot // 仅在系统骨架已就绪后访问
	themes                         uint32
	oceans                         uint8
}

// star 职责：生成恒星物理参数。使用：需要光谱或行星时调用。边界：保持上游每个单精度舍入点。
// 逻辑流：拆分子种子，求未演化质量与年龄，按星型修正温度，缓存按需计算光度、半径与轨道的参数。
func (w *GalaxyWorkspace) star(i int) *starSlot {
	s := &w.stars[i]
	if w.readyMask&(1<<i) != 0 {
		return s
	}
	w.readyMask |= 1 << i
	w.starSeed[i] = int32(w.seq.at(5+i) * math.MaxInt32)
	s.index, s.kind = i, w.starKind[i]
	r := short(w.starSeed[i])
	s.nameSeed = r.seed()
	q := short(r.seed())
	r.pos = 3
	s.planetSeed = r.seed()
	a, b, age, num, f := q.next(), q.next(), q.next(), q.next(), q.next()
	n1, n2, n3 := float32(num*.1+.95), float32(f*.4+.8), float32(f*9+1)
	var mf float64
	if i != 0 {
		mf = q.next()
	}
	s.lifeFactor = q.next()
	re := q.next()*.4 - .2
	s.hiveSeed = q.seed()
	var m float32
	switch {
	case i == 0:
		m = pow32(2, clamp(normal(0, .08, a, b), -.2, .2))
	case s.kind == WhiteDwarf:
		m = float32(1 + b*5)
	case s.kind == NeutronStar:
		m = float32(7 + a*11)
	case s.kind == BlackHole:
		m = float32(18 + a*b*30)
	default:
		exp := w.starSpecial[i]
		if exp == 0 {
			avg, sd := lerp32(-.98, .88, float32(i)/float32(w.desc.StarCount-1)), float32(.33)
			if s.kind == GiantStar {
				avg, sd = 1.6, .3
				if re > -.08 {
					avg = -1.5
				}
			} else if avg >= 0 {
				avg += .65
			} else {
				avg -= .65
			}
			exp = normal(avg, sd, a, b)
			if exp > 0 {
				exp *= 2
			}
			exp = clamp(exp, -2.4, 4.65)
		}
		m = pow32(2, float32(float64(exp)+(mf-.5)*.2+1))
	}
	s.baseMass = m
	s.mass = m
	switch {
	case i == 0:
		s.age = float32(age*.4 + .3)
	case s.kind == GiantStar:
		s.age = float32(age*.04 + .96)
	case s.kind >= WhiteDwarf:
		s.age = float32(age*.4 + 1)
	case m >= .8:
		s.age = float32(age*.7 + .2)
	case m >= .5:
		s.age = float32(age*.4 + .1)
	default:
		s.age = float32(age*.12 + .02)
	}
	t := float32(1-float64(pow32(min(s.age, 1), 20))*.5) * m
	tf := float64(t)
	s.temp = float32(math.Pow(tf, .56+.14/(math.Log(tf+4)/math.Log(5)))*4450 + 1300)
	class := math.Log((float64(s.temp)-1300)/4500)/math.Log(2.6) - .5
	if class < 0 {
		class *= 4
	}
	class = clamp(class, -4, 2)
	s.spec = SpectrType(int(math.RoundToEven(class)) + 4)
	if s.kind >= WhiteDwarf {
		s.spec = SpectrX
	}
	s.color = clamp(float32((class+3.5)*.2), 0, 1)
	s.t, s.n1, s.n2, s.class, s.re = t, n1, n2, float32(class), re
	lf := float32(1)
	switch s.kind {
	case GiantStar:
		factor := 1 - pow32(s.age, 30)*.5
		s.mass *= factor
		s.temp *= factor
		lf = 1.6
	case WhiteDwarf:
		s.mass = m * .2 * n1
		s.temp = n2 * 150000
		s.color = .7
		lf = .04 * n1
	case NeutronStar:
		s.mass = m * .2 * n1
		s.temp = n3 * 1e7
		s.color = 1
		lf = .1 * n1
	case BlackHole:
		s.mass = m * 2.5 * n2
		s.temp = 0
		s.color = 1
		lf = .001 * n1
	}
	s.lf = lf
	return s
}

// luminosity 职责：延迟计算显示光度。使用：光度规则和视图。边界：光谱判定不需要这两次幂。
func (w *GalaxyWorkspace) luminosity(s *starSlot) float32 {
	bit := uint64(1) << s.index
	if w.lumMask&bit == 0 {
		w.lumMask |= bit
		s.lum = round32(pow32(pow32(s.t, .7)*s.lf, .33)*1000) / 1000
	}
	return s.lum
}

// orbitScale 职责：按需求轨道缩放值和宜居带。使用：轨道、戴森半径和主题。边界：致密星的宜居带严格为零。
func (w *GalaxyWorkspace) orbitScale(s *starSlot) {
	bit := uint64(1) << s.index
	if w.scaleMask&bit != 0 {
		return
	}
	w.scaleMask |= bit
	s.light = pow32(1.7, s.class+2)
	s.hab = s.light + .25
	if s.index == 0 {
		s.hab = s.light + .2
	}
	s.scale = pow32(1.35, s.class+2)
	if s.scale < 1 {
		s.scale += (1 - s.scale) * .6
	}
	switch s.kind {
	case GiantStar:
		s.hab *= 9
		s.light = 3 * s.hab
		s.scale *= 3.3
	case WhiteDwarf:
		s.light *= .2 * s.n1
		s.hab *= .15 * s.n2
	case NeutronStar:
		s.light *= 3 * s.n1
		s.hab = 0
		s.scale *= 1.5 * s.n1
	case BlackHole:
		s.light *= .4 * s.n1
		s.hab = 0
	}
}

// dysonRadius 职责：仅在使用半径时计算星体半径与戴森球半径。使用：详情及半径规则。边界：巨星分支不计算普通半径。
func (w *GalaxyWorkspace) dysonRadius(s *starSlot) int {
	bit := uint64(1) << s.index
	if w.dysonMask&bit != 0 {
		return s.dyson
	}
	w.dysonMask |= bit
	w.orbitScale(s)
	m := float64(s.baseMass)
	if s.kind == GiantStar {
		g := float32(math.Pow(5, math.Abs(math.Log10(m)-.7)) * 5)
		if g > 10 {
			g = (ln32(g*.1) + 1) * 10
		}
		s.radius = g * s.n2
	} else {
		s.radius = float32(math.Pow(m, .4) * math.Exp2(s.re))
		if s.kind == WhiteDwarf {
			s.radius *= .2
		} else if s.kind == NeutronStar {
			s.radius *= .15
		}
	}
	s.dyson = int(round32(max(s.scale*.28, s.radius*.045)*800)) * 100
	return s.dyson
}

// lifetime 职责：计算恒星寿命。使用：详情投影时调用。边界：高寿命分段进行对数压缩。
func (s *starSlot) lifetime() float32 {
	m := float64(s.baseMass)
	base, mul, delta := 5., .5, 0.
	if m < 2 {
		base = 2 + .4*(1-m)
	}
	switch s.kind {
	case GiantStar:
		mul = .58
	case WhiteDwarf:
		delta = 10000
	case NeutronStar:
		delta = 1000
	}
	x := float32(10000*math.Pow(.1, math.Log(m*mul)/math.Log(base)+1)*(s.lifeFactor*.2+.9) + delta)
	if s.index == 0 {
		return x
	}
	x *= s.age
	if x > 5000 {
		x = float32((float64(ln32(x/5000)) + 1) * 5000)
	}
	if x > 8000 {
		x = float32((float64(ln32(ln32(ln32(x/8000)+1)+1)) + 1) * 8000)
	}
	return x / s.age
}
