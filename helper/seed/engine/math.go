package engine

// 文件职责：固定浮点舍入点。使用：生成物理参数与地形时复用。边界：不提升中间单精度运算。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import "math"

// sqrt32 职责：求平方根。使用：向量归一化。边界：不调整负输入。
func sqrt32(a float32) float32 { return float32(math.Sqrt(float64(a))) }

// abs32 职责：求绝对值。使用：向量及主题判定。边界：保持单精度。
func abs32(a float32) float32 { return float32(math.Abs(float64(a))) }

// round32 职责：取最近偶数。使用：显示和离散化。边界：半数向偶数舍入。
func round32(a float32) float32 { return float32(math.RoundToEven(float64(a))) }

// clamp 职责：限制数值范围。使用：插值和概率计算。边界：闭区间。
func clamp[T int | float32 | float64](a, lo, hi T) T { return max(lo, min(hi, a)) }

// lerp32 职责：限幅线性插值。使用：恒星与噪声计算。边界：保持单精度。
func lerp32(a, b, t float32) float32 { return a + (b-a)*clamp(t, 0, 1) }

// normal 职责：采样正态分布。使用：恒星质量和巢穴数。边界：两个随机数顺序固定。
func normal(avg, sd float32, u, v float64) float32 {
	return avg + sd*float32(math.Sqrt(-2*math.Log(1-u))*math.Sin(2*math.Pi*v))
}
