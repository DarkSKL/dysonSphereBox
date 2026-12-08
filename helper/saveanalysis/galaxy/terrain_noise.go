package galaxy

// 文件职责：求取地形的三维单纯形噪声。使用：按种子初始化只读置换和梯度。
// 边界：轴值相等时保持原有的 X、Y、Z 优先级，各角点按原顺序相加。
import "math"

type simplexNoise struct {
	permutation [256]uint8
	gradients   [256]Vector
}

// newSimplexNoise 按游戏随机序列生成置换，并为每个最终索引预取其三维梯度。
func newSimplexNoise(seed int32) *simplexNoise {
	noise := new(simplexNoise)
	random := newRandom(seed)
	for i := range noise.permutation {
		noise.permutation[i] = uint8(i)
	}
	for i := range noise.permutation {
		j := int(random.unit() * 256)
		noise.permutation[i], noise.permutation[j] = noise.permutation[j], noise.permutation[i]
	}
	directions := [...]Vector{
		{1, 1, 0}, {-1, 1, 0}, {1, -1, 0}, {-1, -1, 0},
		{1, 0, 1}, {-1, 0, 1}, {1, 0, -1}, {-1, 0, -1},
		{0, 1, 1}, {0, -1, 1}, {0, 1, -1}, {0, -1, -1},
	}
	for i, v := range noise.permutation {
		noise.gradients[i] = directions[v%12]
	}
	return noise
}

// cornerNoise 取一个角对噪声的贡献。uint8 加法对应原来复制两份的周期为 256 的置换表。
func (p *simplexNoise) cornerNoise(i, j, k uint8, x, y, z float64) float64 {
	attenuation := .6 - x*x - y*y - z*z
	if attenuation < 0 {
		return 0
	}
	gradient := p.gradients[i+p.permutation[j+p.permutation[k]]]
	attenuation *= attenuation
	return attenuation * attenuation * (gradient.X*x + gradient.Y*y + gradient.Z*z)
}

// noise 直接确定四面体的两个中间角，负坐标和相等分量沿用原版取整与顺序。
func (p *simplexNoise) noise(x, y, z float64) float64 {
	const spacing = 1.0 / 6
	skew := (x + y + z) * (1.0 / 3)
	i, j, k := int(math.Floor(x+skew)), int(math.Floor(y+skew)), int(math.Floor(z+skew))
	unskew := float64(i+j+k) * spacing
	x -= float64(i) - unskew
	y -= float64(j) - unskew
	z -= float64(k) - unskew
	var x1, y1, z1, x2, y2, z2 uint8
	if x >= y {
		if y >= z {
			x1, x2, y2 = 1, 1, 1
		} else if x >= z {
			x1, x2, z2 = 1, 1, 1
		} else {
			z1, x2, z2 = 1, 1, 1
		}
	} else if x >= z {
		y1, x2, y2 = 1, 1, 1
	} else if y >= z {
		y1, y2, z2 = 1, 1, 1
	} else {
		z1, y2, z2 = 1, 1, 1
	}
	a, b, c := uint8(i), uint8(j), uint8(k)
	sum := p.cornerNoise(a, b, c, x, y, z)
	sum += p.cornerNoise(a+x1, b+y1, c+z1, x-float64(x1)+spacing, y-float64(y1)+spacing, z-float64(z1)+spacing)
	sum += p.cornerNoise(a+x2, b+y2, c+z2, x-float64(x2)+2*spacing, y-float64(y2)+2*spacing, z-float64(z2)+2*spacing)
	sum += p.cornerNoise(a+1, b+1, c+1, x-1+3*spacing, y-1+3*spacing, z-1+3*spacing)
	return sum * 32.696434
}

// fractal 职责：叠加多层噪声；使用：高度生成；边界：振幅和波长分别按原版参数推进。
func (p *simplexNoise) fractal(x, y, z float64, octaves int, persistence, lacunarity float64) float64 {
	return p.fractalWithAmplitude(x, y, z, octaves, persistence, lacunarity, .5, false)
}

// fractalWithAmplitude 职责：累积带初始振幅的噪声；使用：冰面地形；边界：ridge 模式逐层取绝对值。
func (p *simplexNoise) fractalWithAmplitude(x, y, z float64, octaves int, persistence, lacunarity, amplitude float64, ridge bool) float64 {
	sum := 0.0
	for i := 0; i < octaves; i++ {
		noise := p.noise(x, y, z) * amplitude
		if ridge {
			noise = math.Abs(noise)
		}
		sum += noise
		amplitude *= persistence
		x, y, z = x*lacunarity, y*lacunarity, z*lacunarity
	}
	return sum
}
