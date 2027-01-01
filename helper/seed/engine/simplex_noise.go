package engine

// 文件职责：实现三维单纯形噪声与分形叠加。使用：各地形算法共用。边界：置换表在工作区内原地初始化。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import "math"

// simplex 职责：保持八位周期置换。使用：每个噪声源独立。边界：索引按字节自然回绕。
type simplex struct {
	perm  [256]uint8    // 种子置换
	mod12 [256]uint8    // 按置换得到的梯度编号
	axes  [256][3]uint8 // 每个格子的符号轴选择，免除多次间接寻址
}

// init 职责：依次交换置换表。使用：使用地形子种子。边界：每次在完整区间中选取。
func (n *simplex) init(seed int32) {
	r := newRand(seed)
	for i := range n.perm {
		n.perm[i] = uint8(i)
	}
	for i := range n.perm {
		j := r.n(256)
		n.perm[i], n.perm[j] = n.perm[j], n.perm[i]
	}
	for i, v := range n.perm {
		n.mod12[i] = v % 12
		n.axes[i] = axesForGradient[n.mod12[i]]
	}
}

// axesForGradient 职责：预先编码十二个梯度方向。使用：从正负轴分量取两项相加。边界：索引按置换后的梯度编号读取。
var axesForGradient = [12][3]uint8{{0, 2, 4}, {1, 2, 4}, {0, 3, 4}, {1, 3, 4}, {0, 4, 2}, {1, 4, 2}, {0, 5, 2}, {1, 5, 2}, {2, 4, 0}, {3, 4, 0}, {2, 5, 0}, {3, 5, 0}}

// corner 职责：计算单角衰减贡献。使用：四角累加。边界：支撑范围外为零。
func corner(g *[3]uint8, x, y, z float64) float64 {
	t := .6 - x*x - y*y - z*z
	if t < 0 {
		return 0
	}
	t *= t
	a := [6]float64{x, -x, y, -y, z, -z}
	// 第三轴的零系数也保留原操作数的符号，负零时与原始三项点积一致。
	return t * t * (a[g[0]] + a[g[1]] + math.Float64frombits(math.Float64bits(a[g[2]])&(1<<63)))
}

// gradient 职责：查表获取梯度编号。使用：四个角点独立计算。边界：以字节下标自然回绕。
func (n *simplex) gradient(i, j, k uint8) *[3]uint8 { return &n.axes[i+n.perm[j+n.perm[k]]] }

// noise 职责：计算三维噪声。使用：单点采样。边界：相等坐标遵循固定优先级。
func (n *simplex) noise(x, y, z float64) float64 {
	s := (x + y + z) * (1. / 3)
	a, b, c := math.Floor(x+s), math.Floor(y+s), math.Floor(z+s)
	t := (a + b + c) * (1. / 6)
	x -= a - t
	y -= b - t
	z -= c - t
	i, j, k := uint8(int(a)), uint8(int(b)), uint8(int(c))
	first := corner(n.gradient(i, j, k), x, y, z)
	var b2, c2 float64
	switch {
	case x >= y && y >= z:
		b2 = corner(n.gradient(i+1, j, k), x-1+1./6, y+1./6, z+1./6)
		c2 = corner(n.gradient(i+1, j+1, k), x-1+1./3, y-1+1./3, z+1./3)
	case x >= y && x >= z:
		b2 = corner(n.gradient(i+1, j, k), x-1+1./6, y+1./6, z+1./6)
		c2 = corner(n.gradient(i+1, j, k+1), x-1+1./3, y+1./3, z-1+1./3)
	case x >= y:
		b2 = corner(n.gradient(i, j, k+1), x+1./6, y+1./6, z-1+1./6)
		c2 = corner(n.gradient(i+1, j, k+1), x-1+1./3, y+1./3, z-1+1./3)
	case y < z:
		b2 = corner(n.gradient(i, j, k+1), x+1./6, y+1./6, z-1+1./6)
		c2 = corner(n.gradient(i, j+1, k+1), x+1./3, y-1+1./3, z-1+1./3)
	case x < z:
		b2 = corner(n.gradient(i, j+1, k), x+1./6, y-1+1./6, z+1./6)
		c2 = corner(n.gradient(i, j+1, k+1), x+1./3, y-1+1./3, z-1+1./3)
	default:
		b2 = corner(n.gradient(i, j+1, k), x+1./6, y-1+1./6, z+1./6)
		c2 = corner(n.gradient(i+1, j+1, k), x-1+1./3, y-1+1./3, z+1./3)
	}
	return 32.696434 * (first + b2 + c2 + corner(n.gradient(i+1, j+1, k+1), x-1+.5, y-1+.5, z-1+.5))
}

// fbm 职责：叠加多频噪声。使用：普通地形调用。边界：初始振幅为二分之一。
func (n *simplex) fbm(x, y, z float64, count int, amp, freq float64) float64 {
	sum, k := 0., .5
	for range count {
		sum += n.noise(x, y, z) * k
		k *= amp
		x *= freq
		y *= freq
		z *= freq
	}
	return sum
}

// level 职责：平滑台阶插值。使用：按算法指定次数和高度。边界：负数向下取整。
func level(x, h float64, n int) float64 {
	x /= h
	i := math.Floor(x)
	x -= i
	for range n {
		x = (3 - x - x) * x * x
	}
	return (i + x) * h
}
