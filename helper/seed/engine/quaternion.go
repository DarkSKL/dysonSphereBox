package engine

// 文件职责：实现轴角与四元数旋转。使用：出生点和矿脉使用。边界：区分轨道旋转与矿脉基向量算法。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import "math"

// quat 职责：保存四元数。使用：连乘轨道旋转。边界：实部位于末位。
type quat struct{ x, y, z, w float32 }

// angleAxis 职责：构造角度旋转。使用：传入单位轴。边界：仅使用正交坐标轴。
func angleAxis(a float32, axis vec) quat {
	h := float64(a * math.Pi / 180 * .5)
	v := axis.mul(float32(math.Sin(h)))
	return quat{v.x, v.y, v.z, float32(math.Cos(h))}
}

// mul 职责：按顺序合成旋转。使用：叠加母星和卫星姿态。边界：非交换运算。
func (q quat) mul(b quat) quat {
	return quat{q.x*b.w + q.y*b.z - q.z*b.y + q.w*b.x, -q.x*b.z + q.y*b.w + q.z*b.x + q.w*b.y, q.x*b.y - q.y*b.x + q.z*b.w + q.w*b.z, -q.x*b.x - q.y*b.y - q.z*b.z + q.w*b.w}
}

// rotate 职责：旋转星体坐标。使用：反向时传负号。边界：不归一化结果。
func (q quat) rotate(v vec, sign float32) vec {
	a := vec{q.x, q.y, q.z}
	v = v.mul(2)
	return v.mul(q.w*q.w - .5).add(a.cross(v).mul(q.w * sign)).add(a.mul(a.dot(v)))
}

// axes 职责：把正北轴旋转到矿群方向。使用：取旋转矩阵的第一和第三列。边界：反向时绕横轴翻转。
func (v vec) axes() (vec, vec) {
	n := v.unit()
	x, z, w := float32(1), float32(0), float32(0)
	if n.y >= -.999999 {
		s := sqrt32((1 + n.y) * 2)
		inv := 1 / s
		x, z, w = n.z*inv, -n.x*inv, s*.5
		m := sqrt32(x*x + z*z + w*w)
		x, z, w = x/m, z/m, w/m
	}
	return vec{1 - z*(z*2), w * (z * 2), x * (z * 2)}, vec{x * (z * 2), -w * (x * 2), 1 - x*(x*2)}
}
