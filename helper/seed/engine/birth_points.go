package engine

// 文件职责：推算出生位置与保底铁铜坐标。使用：出生行星模拟时使用。边界：仅在出生恒星原点计算。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import "math"

// pose85 职责：预测八十五秒时的位姿。使用：提供出生行星朝向。边界：母星最多一层。
func (p *planetSlot) pose85(s *starSlot) (vec, quat, quat) {
	a := 85/p.period + float64(p.phase)/360
	a = (a - float64(int(a+.1))) * 2 * math.Pi
	x := float64(p.radius)
	pos := vec{float32(math.Cos(a) * x), 0, float32(math.Sin(a) * x)}
	f := vec{0, 0, 1}
	q := angleAxis(p.long, up).mul(angleAxis(p.incl, f))
	var base vec
	if p.parent >= 0 {
		var parent quat
		base, parent, _ = s.planets[p.parent].pose85(s)
		q = parent.mul(q)
	}
	b := 85/p.rotation + float64(p.rotationPhase)/360
	return q.rotate(pos, 1).add(base), q, q.mul(angleAxis(p.tilt, f)).mul(angleAxis(float32((b-float64(int(b+.1)))*360), vec{0, -1, 0}))
}

// signed 职责：采样对称区间。使用：出生与矿群偏移。边界：转换为单精度前保持双精度。
func (r *DotNet35Random) signed() float32 { return float32(r.next()*2 - 1) }

// birthPoints 职责：选取出生点和铁铜保底矿。使用：仅出生主题调用。边界：超出重试次数使用两极。
// 逻辑流：用恒星方向建立切平面，扰动出生点，选择成对矿群，检查中心与周围八点高度。
func (raw *planetRawData) birthPoints(s *starSlot, p *planetSlot) (vec, vec, vec) {
	r := newRand(p.params.birthSeed)
	pos, _, rot := p.pose85(s)
	dir := rot.rotate(pos.mul(-40000), -1).unit().unit()
	a := dir.cross(up).unit()
	b := a.cross(dir).unit()
	for range 256 {
		v := dir.add(a.mul(r.signed() * .5)).add(b.mul(r.signed() * .5)).unit()
		a = v.cross(up).unit()
		b = a.cross(v).unit()
		for range 10 {
			x, y := r.signed(), r.signed()
			m := sqrt32(x*x + y*y)
			if m > 1e-10 {
				x, y = x/m*.1, y/m*.1
			} else {
				x, y = 0, 0
			}
			u := v.add(a.mul(x)).add(b.mul(y)).unit()
			t := v.add(a.mul(-x + r.signed()*.06)).add(b.mul(-y + r.signed()*.06)).unit()
			if raw.query(v) <= 200.2 || raw.query(u) <= 200.2 || raw.query(t) <= 200.2 {
				continue
			}
			valid := true
			for _, pt := range [2]vec{u, t} {
				for _, axis := range [2]vec{a, b} {
					d := axis.mul(.03)
					if raw.query(pt.add(d).unit()) <= 200.2 || raw.query(pt.sub(d).unit()) <= 200.2 {
						valid = false
						break
					}
				}
			}
			if valid {
				return v.mul(float32(200.2) + 1.45).unit().mul(.75), u.unit(), t.unit()
			}
		}
	}
	return up.mul(.75), up, vec{0, -1, 0}
}
