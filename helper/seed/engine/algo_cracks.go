package engine

// 文件职责：生成台地、裂隙与地下层。使用：三、五、六、十及十四号地形。边界：保留各算法单独的下限。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import "math"

// warp 职责：扭曲采样空间。使用：台地和椭圆地形使用。边界：第三分量依赖扭曲后的第一分量。
func warp(x, y, z, k float64) (float64, float64, float64) {
	x += math.Sin(y*.15) * k
	return x, y + math.Sin(z*.15)*k, z + math.Sin(x*.15)*k
}

// blend 职责：线性外插。使用：台地分段连接。边界：不限制权重。
func blend(a, b, t float64) float64 { return a + (b-a)*t }

// plateau 职责：以参考噪声塑造台地。使用：三号和十四号共用。边界：坐标已经扭曲。
func (a *planetAlgorithm) plateau(x, y, z float64) float64 {
	n := a.n1.fbm(x, y*1.1, z, 6, .5, 1.8)
	b := a.n2.fbm(x*1.3+.5, y*2.8+.2, z*1.3+.7, 3, .5, 2) * 2
	// 次层非正时，乘绝对值再减 0.35 的结果必被截到零，不必采样参考层。
	if b <= 0 {
		return n*2 + .92
	}
	ref := a.n2.fbm(x*.8, y*.8, z*.8, 2, .5, 2) * 2
	return n*2 + .92 + clamp(b*math.Abs(ref+.5)-.35, 0, 1)
}

// terrace 职责：插值多层台地。使用：三号地形。边界：不同层分别叠加细节。
func (a *planetAlgorithm) terrace(x, y, z float64) float64 {
	x, y, z = warp(x, y, z, 3)
	x *= .007
	y *= .007
	z *= .007
	f := a.plateau(x, y, z)
	if f < 0 {
		f *= 2
	}
	t := level(f, 1, 2)
	if t > 0 {
		t = blend(level(t, 1, 4), t, a.mx)
	}
	var d float64
	if t > 0 {
		d = a.n2.fbm(x*6, y*12, z*6, 2, .5, 2) * 2
		d = blend(d, d*.1, a.mx)
	}
	layer := func(lo, mid, hi float64) float64 {
		switch {
		case t > 2:
			return blend(mid, hi, t-2) + d*.12
		case t > 1:
			return blend(.3, mid, t-1) + d*.12
		case t > 0:
			return blend(0, .3, t) + d*.1
		default:
			return blend(lo, 0, t+1)
		}
	}
	return 200 + blend(layer(-4, 1.4, 2.7), layer(-1, 1.2, 2), a.mx) + .2
}

// cracks 职责：计算液面侵蚀和裂隙。使用：多套地形按标签复用。边界：十四号的地下扰动使用扭曲坐标。
func (a *planetAlgorithm) cracks(x, y, z float64) float64 {
	n, m := &a.n1, &a.n2
	freq, depth := .007, .16
	if a.id >= 10 {
		n, m = &a.n3, &a.n4
	}
	if a.id == 14 {
		freq /= 2
		depth = .12
	}
	cell := func(x, y, z float64) float64 { return level(x*freq, 1, 1) + n.noise(x*.05, y*.05, z*.05)*.04 }
	u, v, w := cell(x, y, z), cell(y, z, x), cell(z, x, y)
	c := math.Abs(m.noise(u, v, w))
	q := clamp((depth-c)*10, 0, 1)
	q *= q
	// 裂隙强度为零时液面项整体为零。保持后续乘法次序，不改变截断高度。
	var fluid float64
	if q != 0 {
		fluid = clamp((n.fbm(y*.005, z*.005, x*.005, 4, .5, 2)+.22)*5, 0, 1)
	}
	base, k := 0., 1.
	if a.id == 10 {
		base = a.elliptic(x, y, z)
		k = (2 - base) / 2
	}
	h := base - q*1.2*fluid*k
	if a.id == 14 {
		x, y, z = warp(x, y, z, 3)
		if h >= 0 {
			h = level(level(max(a.plateau(x*.007, y*.007, z*.007), 0), 1, 2), 1, 4)
		}
	} else if h >= 0 {
		h += (c*.25 + math.Abs(m.fbm(u*1.5, v*1.5, w*1.5, 2, .5, 2))*.6) * k
	}
	h -= .1
	if a.id == 10 {
		return 200 + h + .1
	}
	if h < -.3 {
		t := min(-.3-h, 1)
		d := (3 - t - t) * t * t
		scale := 3.7
		if a.id == 14 {
			scale = 10
		}
		h = -.3 - d*scale
		if a.id != 6 {
			h += d * d * d * d * (a.n2.noise(x*.16, y*.16, z*.16) - 1) * .5
		}
	}
	if a.id == 6 && h <= -.8 {
		h = max(-1.2, (-level(max(.3, q), .7, 2)-c)*.9)
	}
	return 200 + h + .2
}
