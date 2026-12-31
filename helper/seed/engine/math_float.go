package engine

// 文件职责：复现 WASM 运行库单精度对数与幂的中间舍入。使用：用于星体与矿量参数。边界：仅实现生成器涉及的正数范围。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import "math"

// 算法源自 FreeBSD msun 的 e_powf.c 和 e_logf.c，参考 rust-lang/compiler-builtins 的 libm 实现。
// 对应版权声明保留在同目录 LICENSE-msun.txt。
// high 职责：截取浮点尾数高段。使用：分拆对数乘积。边界：不是四舍五入。
func high(x float32) float32 { return math.Float32frombits(math.Float32bits(x) & 0xfffff000) }

// ln32 职责：计算单精度自然对数。使用：寿命压缩及资源倍率。边界：非规格化输入使用标准库。
func ln32(x float32) float32 {
	if x < 0x1p-126 {
		return float32(math.Log(float64(x)))
	}
	u := math.Float32bits(x) + (0x3f800000 - 0x3f3504f3)
	k := float32(int(u>>23) - 127)
	f := math.Float32frombits((u&0x7fffff)+0x3f3504f3) - 1
	s := f / (2 + f)
	z := s * s
	w := z * z
	r := z*(.66666662693+w*.28498786688) + w*(.40000972152+w*.24279078841)
	h := .5 * f * f
	return s*(h+r) + k*9.0580006145e-6 - h + f + k*.69313812256
}

// pow32 职责：复现单精度幂。使用：轨道扰动与物理参数计算。边界：特殊范围回退标准库。
// 逻辑流：缩减到一或一点五附近，分段展开二进制对数，分离指数整数部分，再恢复单精度有效位。
func pow32(x, y float32) float32 {
	if x == 2 {
		return float32(math.Exp2(float64(y)))
	}
	if y == 0 || x == 1 {
		return 1
	}
	if y == 1 {
		return x
	}
	if y == 2 {
		return x * x
	}
	if y == .5 {
		return sqrt32(x)
	}
	if x < 0x1p-126 {
		return float32(math.Pow(float64(x), float64(y)))
	}
	bits := math.Float32bits(x)
	e := float32(int(bits>>23) - 127)
	mant := bits & 0x7fffff
	bits = mant | 0x3f800000
	bp, dh, dl := float32(1), float32(0), float32(0)
	k := uint32(0)
	if mant >= 0x5db3d7 {
		e++
		bits -= 0x800000
	} else if mant > 0x1cc471 {
		bp, dh, dl, k = 1.5, .584960938, 1.56322085e-6, 1<<21
	}
	a := math.Float32frombits(bits)
	u, v := a-bp, 1/(a+bp)
	s := u * v
	sh := high(s)
	th := math.Float32frombits((((bits >> 1) & 0xfffff000) | 0x20000000) + 0x00400000 + k)
	tl := a - (th - bp)
	sl := v * ((u - sh*th) - sh*tl)
	z := s * s
	r := z * z * (.60000002384 + z*(.42857143283+z*(.33333334327+z*(.27272811532+z*(.23066075146+z*.20697501302)))))
	r += sl * (sh + s)
	z = sh * sh
	th = high(3 + z + r)
	tl = r - ((th - 3) - z)
	u = sh * th
	v = sl*th + tl*s
	ph := high(u + v)
	pl := v - (ph - u)
	zh := .9619140625 * ph
	zl := -.00011736857402*ph + pl*.96179670095 + dl
	t1 := high(((zh + zl) + dh) + e)
	t2 := zl - (((t1 - e) - dh) - zh)
	yh := high(y)
	pl = (y-yh)*t1 + y*t2
	ph = yh * t1
	z = pl + ph
	if abs32(z) >= 125 {
		return float32(math.Pow(float64(x), float64(y)))
	}
	n := 0
	if abs32(z) > .5 {
		n = int(math.Round(float64(z)))
		ph -= float32(n)
	}
	t := math.Float32frombits(math.Float32bits(pl+ph) & 0xffff8000)
	u = t * .693145752
	v = (pl-(t-ph))*.69314718246 + t*1.42860654e-6
	z = u + v
	w := v - (z - u)
	t = z * z
	t1 = z - t*(.16666667163+t*(-.002777777845+t*(6.613755977e-5+t*(-1.6533901999e-6+t*4.1381369442e-8))))
	r = z*t1/(t1-2) - (w + z*w)
	return math.Float32frombits(math.Float32bits(1-(r-z)) + uint32(n<<23))
}
