package engine

// 文件职责：逐位复现旧版 .NET 随机序列。使用：用于独立生成流。边界：保留有符号回绕。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import "math"

// DotNet35Random 职责：保存减法随机数环。使用：每个生成流独占。边界：不并发共享。
type DotNet35Random struct {
	state [56]int32
	i, j  int
}

// initRand 职责：保留逐步初始化算法。使用：构造系数表并处理例外种子。边界：实际种子回退时校正码必须为零。
func initRand(seed int32, code int) (DotNet35Random, int32, int32) {
	var r DotNet35Random
	r.j = 31
	if seed < 0 {
		seed = -seed
	}
	a, b, k := int32(161803398)-seed, int32(1), 0
	r.state[55] = a
	for range 54 {
		k += 21
		if k >= 55 {
			k -= 55
		}
		r.state[k] = b
		a, b = b, randDiff(a, b)
	}
	x, y := r.state[24], int32(0)
	for pass := range 4 {
		for i := 1; i <= 24; i++ {
			r.state[i] = randDiff(r.state[i], r.state[i+31])
		}
		if pass == 0 && code&1 != 0 {
			r.state[24] = randDiff(r.state[24], 2)
		}
		for i := 25; i <= 55; i++ {
			r.state[i] = randDiff(r.state[i], r.state[i-24])
		}
		if pass == 0 {
			y = r.state[31]
			if code&2 != 0 {
				r.state[55] = int32((int64(r.state[55]) + 2) % math.MaxInt32)
			}
		}
	}
	return r, x, y
}

// randDiff 职责：取随机环差值。使用：初始化与步进共用。边界：先按有符号整数回绕。
func randDiff(a, b int32) int32 { v := a - b; return v + (v >> 31 & math.MaxInt32) }

// step 职责：推进一格并读取原始整数。使用：系数推演与抽样共用。边界：保留有符号减法。
func (r *DotNet35Random) step() int32 {
	i, j := r.i+1, r.j+1
	if i == 56 {
		i = 1
	}
	if j == 56 {
		j = 1
	}
	r.i, r.j = i, j
	n := randDiff(r.state[i], r.state[j])
	r.state[i] = n
	return n
}

// next 职责：输出单位区间随机数。使用：长流每次推进一格。边界：保留倒数乘法舍入。
func (r *DotNet35Random) next() float64 { return float64(r.step()) * (1. / math.MaxInt32) }

// f32 职责：输出单精度随机数。使用：生成主题和矿脉。边界：只在返回时截断。
func (r *DotNet35Random) f32() float32 { return float32(r.next()) }

// seed 职责：输出下一子种子。使用：驱动派生随机流。边界：先乘回最大值再截断。
func (r *DotNet35Random) seed() int32 { return int32(r.next() * math.MaxInt32) }

// n 职责：生成上界开区间内的整数。使用：离散采样。边界：单选项不消耗随机数。
func (r *DotNet35Random) n(n int) int {
	if n <= 1 {
		return 0
	}
	return int(r.next() * float64(n))
}
