package engine

// 文件职责：复现 WASM 球面插值单精度函数。使用：兼容旧星图的地形网格。边界：输入仅覆盖第一象限。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import "math"

// 系数与算法参考 FreeBSD msun 的单精度三角函数，版权声明见 LICENSE-msun.txt。
// gridAcos 职责：计算方向夹角。使用：只供正交极点间插值。边界：输入已经限制到零至一。
func gridAcos(x float32) float32 {
	const hi, lo = float32(1.5707962513), float32(7.5497894159e-8)
	r := func(z float32) float32 {
		return z * (.16666586697 + z*(-.042743422091-z*.008656363003)) / (1 - z*.70662963390)
	}
	if x >= 1 {
		return 0
	}
	if x <= 0x1p-26 {
		return hi
	}
	if x < .5 {
		return hi - (x - (lo - x*r(x*x)))
	}
	z := (1 - x) * .5
	s := sqrt32(z)
	d := high(s)
	return 2 * (d + (r(z)*s + (z-d*d)/(s+d)))
}

// gridTrig 职责：计算第一象限正余弦。使用：使用旧版运行库近似多项式。边界：不能替代任意角度的三角函数。
func gridTrig(angle float32) (float32, float32) {
	x := float64(angle)
	swap := x > math.Pi/4
	if swap {
		x = math.Pi/2 - x
	}
	z := x * x
	w := z * z
	v := z * x
	s := float32((x + v*(-.166666666416265235595+z*.0083333293858894631756)) + v*w*(-.000198393348360966317347+z*.0000027183114939898219064))
	c := float32(((1 + z*(-.499999997251031003120)) + w*.0416666233237390631894) + (w*z)*(-.00138867637746099294692+z*.0000243904487962774090654))
	if swap {
		return c, s
	}
	return s, c
}
