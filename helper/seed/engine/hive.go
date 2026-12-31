package engine

// 文件职责：模拟黑雾巢穴。使用：星图和巢穴规则调用。边界：独立使用恒星派生随机流。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import "math"

// hiveCounts 职责：推导最大和初始巢穴数。使用：首次请求时计算。边界：极低初始占领直接返回零。
// 逻辑流：求容量，以距离和色温估计安全系数，正态抽样并对黑洞保底。
func (w *GalaxyWorkspace) hiveCounts(s *starSlot, initial bool) {
	if w.hiveMask&(1<<s.index) != 0 {
		return
	}
	if initial {
		w.hiveMask |= 1 << s.index
	}
	r := short(s.hiveSeed)
	modifier, offset := r.next(), float64(r.n(1000))
	d, c := w.desc.HiveMaxDensity, w.desc.HiveInitialColonize
	multiplier := 1.
	if s.kind >= NeutronStar {
		multiplier = 2
	}
	s.maxHive = int(d*multiplier*1000+offset+.5) / 1000
	s.initialHive = 0
	if !initial || c < .015 {
		return
	}
	cap := float32(s.maxHive)
	avg, sd := float32(0), float32(.5)
	floor, tries := 0, 65
	if s.index == 0 {
		if c*float64(cap) >= .7 {
			floor = 1
		}
		tries = 17
		avg = min(.6*float32(c)*cap, cap)
		if avg < 1 {
			sd = float32(float64(sqrt32(avg))*.29 + .21)
		}
	} else {
		dist := clamp(float32((math.Sqrt(dist2(w.position(s.index), [3]float64{}))-2)/20), 0, 2.5)
		if dist > 1 {
			dist = ln32(ln32(dist)+1) + 1
		}
		color := pow32(s.color, 1.3)
		factor := float32(1)
		switch s.kind {
		case GiantStar:
			color = max(color, .6)
			factor = 1.2
		case WhiteDwarf:
			color = 1.2
			factor = 1.4
		case NeutronStar:
			color = 1.7
			factor = 1.6
		case BlackHole:
			color = 5
			factor = 1.8
		default:
			if s.spec == SpectrO {
				color += .05
				factor = 1.1
			}
		}
		safety := clamp(float32(1-float64(pow32(color*.9+.07, .73))*float64(pow32(dist/1.4, .27))+modifier*.08-.04), 0, 1)
		p := clamp(float32(1-float64(pow32(clamp(safety*1.05-.15, 0, 1), .82))-float64(cap-1)*.05), 0, 1) * float32(1.1-float64(cap)*.1)
		if c > 1 {
			p = lerp32(p, float32(1+(c-1)*.2), float32((c-1)*.5))
		} else {
			p *= float32(c)
		}
		avg = min(p*factor*cap, cap+.75)
		switch {
		case avg <= .01:
			sd = 0
		case avg < 1:
			sd = sqrt32(avg)*2.9 + 2.1
		case avg > 1:
			sd = .3 + .2*avg
		}
	}
	for range tries {
		s.initialHive = int(normal(avg, sd, r.next(), r.next()) + .5)
		if s.initialHive >= 0 && s.initialHive <= s.maxHive {
			break
		}
	}
	s.initialHive = clamp(s.initialHive, floor, s.maxHive)
	if s.kind == BlackHole {
		s.initialHive = max(1, s.initialHive, int(d*1000+offset+.5)/1000)
	}
}
