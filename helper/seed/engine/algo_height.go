package engine

// 文件职责：按主题分派十五套行星地形。使用：高度查询时按值采样。边界：固定数组避免装箱。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import "math"

// planetAlgorithm 职责：保存单星球地形参数。使用：每次切换星球刷新有效字段。边界：无接口和堆切片。
type planetAlgorithm struct {
	grid           *planetGrid // 当前口径下的只读顶点与位置索引
	id             int
	mx, my         float64
	n1, n2, n3, n4 simplex
	pits           [80]crater
}

// prepare 职责：初始化有效噪声源。使用：按算法选择流数量。边界：特殊陨坑在最后初始化。
func (a *planetAlgorithm) prepare(p *planetSlot) {
	a.id, a.mx, a.my = p.algo, p.modX, p.modY
	r := newRand(p.seed)
	if a.id == 0 {
		return
	}
	a.n1.init(r.seed())
	if a.id == 2 || a.id == 8 || a.id == 13 {
		return
	}
	a.n2.init(r.seed())
	if a.id == 10 || a.id == 11 || a.id == 14 {
		a.n3.init(r.seed())
		if a.id != 11 {
			a.n4.init(r.seed())
		}
	}
	if a.id == 4 || a.id == 10 {
		a.craters(&r)
	}
}

// height 职责：根据算法计算单个顶点海拔。使用：高度缓存调用。边界：未量化的双精度结果。
func (a *planetAlgorithm) height(i int) float64 {
	v := a.grid.vertices[i]
	x, y, z := float64(v.x)*200, float64(v.y)*200, float64(v.z)*200
	switch a.id {
	case 0:
		return 200
	case 1, 7, 9:
		return a.layers(x, y, z)
	case 2:
		t := (3 - a.mx - a.mx) * a.mx * a.mx
		k := 1 + 1.3*a.my
		n := a.n1.fbm(x*(.0035*k), y*((.025*t+.0035*(1-t))*k), z*(.0035*k), 6, .45, 1.8)
		h := .6/(math.Abs(n*3+float64(3)*.4)+.6) - .25
		if h < 0 {
			h *= .3
		}
		return 200 + h + .1
	case 3:
		return a.terrace(x, y, z)
	case 4:
		return a.circular(x, y, z)
	case 5, 6, 10, 14:
		return a.cracks(x, y, z)
	case 8:
		k := .002 * a.mx
		n := clamp(a.n1.fbm(x*k, y*(k*a.mx*6.66667), z*k, 6, .45, 1.8)+1+a.my*.01, 0, 2)
		h := 1.
		if n >= 1 {
			n--
			h++
		}
		f := math.Cos(n*math.Pi) * 1.1
		h -= (clamp(math.Copysign((f*f)*(f*f), f), -1, 1) + 1) * .5
		return 200 + h + .1
	case 11:
		d := a.n2.fbm(x*.007*4, y*.007*8, z*.007*4, 3, .5, 2)
		n := a.n1.fbm(x*.007*.6, y*.007*1.5*2.5, z*.007*.6, 6, .45, 1.8)*.95 + d*.05
		p := level(math.Pow((n+1)/2, a.my)+1, 1, 2)
		k := .002 * a.mx
		q := a.n3.fbm(x*k, y*(k*4), z*k, 5, .55, 2)
		return 200 + max((level(math.Pow((q+1)/2, .65), 1, 3)*p-.4)*.9, -.3)
	case 12:
		return a.ridge(v)
	case 13:
		k := .007 * a.mx
		n := a.n1.fbm(x*k, y*k, z*k, 6, .5, 2)
		h := math.Pow((n+1)/2, a.my) * (49. / 16) / 2 * 4
		if h < 1 {
			h *= h
		}
		h = min(h-.2, 4)
		switch {
		case h > 3.5:
			h = 1 + 2*(h-3.5)
		case h > 3:
			h = 1
		case h > 2:
			h = 2 - (h - 2)
		}
		return 200 + h + .1
	}
	panic("未知行星地形")
}

// layers 职责：叠加低频与高频地形。使用：一、七、九号共用。边界：九号单独混合深层。
func (a *planetAlgorithm) layers(x, y, z float64) float64 {
	u, v, w, offset := x*.01, y*.012, z*.01, -.2
	if a.id == 7 {
		u, v, offset = x*.008, y*.01, -2.4
	} else if a.id == 9 {
		u *= .75
		v *= .5
		w *= .75
	}
	n := a.n1.fbm(u, v, w, 6, .5, 2)*3 + offset
	b := a.n2.fbm(x*.0025, y*.0025, z*.0025, 3, .5, 2)*3*.9 + .5
	if b > 0 {
		b *= .5
	}
	h := n + b
	if h > 0 {
		h = level(h*.5, .7, 3)
	} else {
		h = level(h*1.6, .5, 2)
	}
	if a.id == 7 {
		return 200 + h
	}
	if a.id == 9 {
		h += .618
		if h > -1 {
			h *= 1.5
		} else {
			h *= 4
		}
		if h < -a.my {
			t := min(math.Abs(h+a.my)/5, 1)
			k := a.mx
			c := a.n1.fbm(x*.01*k, y*.012*k, z*.01*k, 6, .5, 2)*3 - .2
			h = h*(1-t) + (math.Pow((c+b+5)*.13, 6)*24-24)*t
		}
		if h > 0 {
			h *= .5
		}
	}
	return 200 + h + .2
}

// ridge 职责：叠加山脊噪声与纬度曲线。使用：十二号地形。边界：同一采样复用于两个振幅序列。
func (a *planetAlgorithm) ridge(v vec) float64 {
	k := 1.1 * a.mx
	x, y, z := float64(v.x)*k, float64(v.y)*2.5*a.my*k, float64(v.z)*k
	y -= a.n2.fbm(x, y, z, 3, .4, 2) * .2
	r, b, s, t := 0., 0., .8, .7
	for range 6 {
		n := a.n1.noise(x, y, z)
		r += math.Abs(n * s)
		b += n * t
		s *= .7
		t *= .6
		x *= 2
		y *= 2
		z *= 2
	}
	l := math.Asin(math.Abs(float64(v.y))) * 2 / math.Pi * .9 / .6
	curve := 0.
	if l < 1 {
		u := 1 - l
		curve = u*u*u + u*u*3*l
	}
	h := (math.Pow(clamp((.2+8*(b*(r+b))*r+.5+8)/16, 0, 1)+.5, 1.5) - curve) * 2
	return 200 + (clamp(h, 0, 2)*1.1 - .2)
}
