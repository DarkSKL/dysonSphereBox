package engine

// 文件职责：计算行星轨道与自转。使用：主题、奇观、出生点和详情共用。边界：不靠周期近似推断奇观。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import "math"

// tidalLockedOnly 职责：仅判定同步自转。使用：潮汐规则独立筛选。边界：第十二次抽样是类别，第十四次抽样才是自转分支。
func (p *planetSlot) tidalLockedOnly() bool {
	return p.parent < 0 && p.orbit <= 4 && !p.gas && short(p.info).at(13) > .96
}

// orbitFactor 职责：还原半径扰动。使用：主行星日距和完整卫星轨道。边界：仅扫描卫星时不计算。
func orbitFactor(r shortRand) float32 { return pow32(1.2, float32(r.at(0)*(r.at(1)-.5)*.5)) }

// orbitsForScan 职责：展开筛选与主题所需字段。使用：按母星顺序填充日距。边界：不计算公转周期、卫星半径或完整姿态。
func (w *GalaxyWorkspace) orbitsForScan(s *starSlot) {
	bit := uint64(1) << s.index
	if w.orbitScanMask&bit != 0 {
		return
	}
	w.orbitScale(s)
	for i := range s.count {
		p := &s.planets[i]
		r := short(p.info)
		if p.parent >= 0 {
			p.sun = s.planets[p.parent].radius
		} else {
			a := orbitFactor(r)
			b := [...]float32{0, .4, .7, 1, 1.4, 1.9, 2.5, 3.3, 4.3, 5.5, 6.9, 8.4, 10, 11.7, 13.5, 15.4, 17.5}[p.orbit] * s.scale
			p.radius = b * float32(float64(a-1)/float64(max(b, 1))+1)
			p.sun = p.radius
		}
		p.habRoll, p.typeRoll, p.pick = r.at(10), r.at(11), r.at(12)
		v := r.at(13)
		p.algoRoll, p.mx, p.my = r.at(14), r.at(15), r.at(16)
		p.themeSeed = int32(r.at(17) * math.MaxInt32)
		switch {
		case v < .04:
			p.flags |= LaySide
		case v > .85 && v <= .9:
			p.flags |= ClockwiseRotate
		case p.parent < 0 && p.orbit <= 4 && !p.gas && v > .9:
			if v > .96 {
				p.flags |= TidalLocked
			} else if v > .93 {
				p.flags |= TidalLocked2
			} else {
				p.flags |= TidalLocked4
			}
		}
	}
	w.orbitScanMask |= bit
}

// orbitsFull 职责：补齐查看与出生点所需的公转、自转和姿态。使用：单星系投影或出生矿模拟。边界：不重新选择主题。
func (w *GalaxyWorkspace) orbitsFull(s *starSlot) {
	bit := uint64(1) << s.index
	if w.orbitFullMask&bit != 0 {
		return
	}
	w.orbitsForScan(s)
	for i := range s.count {
		s.planets[i].orbitParams(s)
	}
	w.orbitFullMask |= bit
}

// orbitParams 职责：补齐单颗星球的轨道参数。使用：已推导日距和奇观后调用。边界：母行星公转周期必须先于卫星求出。
func (p *planetSlot) orbitParams(s *starSlot) {
	r := short(p.info)
	p.incl = float32(r.at(2)*16 - 8)
	p.long = float32(r.at(3) * 360)
	p.phase = float32(r.at(4) * 360)
	tilt := r.at(5) * (r.at(6) - .5)
	rot := r.at(7)*r.at(8)*1000 + 400
	p.rotationPhase = float32(r.at(9) * 360)
	v := r.at(13)
	gravity := 1.35385519905204e-6 * float64(s.mass)
	if p.parent >= 0 {
		a := orbitFactor(r)
		p.radius = float32(((1600*float64(p.orbit)+200)*float64(pow32(s.scale, .3))*float64(a+(1-a)*.5) + 800) / 40000)
		p.incl *= 2.2
		gravity = 1.08308421068537e-8
	}
	if s.kind == NeutronStar {
		if p.incl > 0 {
			p.incl += 3
		} else {
			p.incl -= 3
		}
	}
	x := float64(p.radius)
	p.period = math.Sqrt(4 * float64(math.Pi) * float64(math.Pi) * x * x * x / gravity)
	p.tilt = float32(tilt * 60)
	if v < .1 {
		scale, offset := 80., float32(30)
		if v < .04 {
			scale, offset = 39.9, 70
		}
		p.tilt = float32(tilt * scale)
		if p.tilt < 0 {
			p.tilt -= offset
		} else {
			p.tilt += offset
		}
	}
	if p.parent < 0 && p.orbit <= 4 && !p.gas && v > .9 {
		switch {
		case v > .96:
			p.tilt *= .01
			p.rotation = p.period
		case v > .93:
			p.tilt *= .1
			p.rotation = p.period * .5
		default:
			p.tilt *= .2
			p.rotation = p.period * .25
		}
		return
	}
	if p.gas {
		rot *= .2
	} else {
		rot *= [5]float64{1, 1, .5, .2, .15}[s.kind]
	}
	period := p.period
	if p.parent >= 0 {
		period = s.planets[p.parent].period
	} else {
		rot *= float64(pow32(p.radius, .25))
	}
	p.rotation = 1 / (1/period + 1/rot)
	if v > .85 && v <= .9 {
		p.rotation = -p.rotation
	}
}
