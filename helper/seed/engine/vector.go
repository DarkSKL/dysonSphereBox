package engine

// 文件职责：提供单精度向量运算。使用：网格与矿群共用。边界：保持逐分量除法顺序。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import "math"

// vec 职责：球面向量。使用：坐标及方向计算。边界：值传递。
type vec struct{ x, y, z float32 }

// up 职责：指定正北轴。使用：球面旋转基准。边界：全局只读。
var up = vec{0, 1, 0}

// add 职责：相加位移。使用：球面偏移。边界：不自动归一化。
func (v vec) add(b vec) vec { return vec{v.x + b.x, v.y + b.y, v.z + b.z} }

// sub 职责：相减位移。使用：距离与插值。边界：不自动归一化。
func (v vec) sub(b vec) vec { return vec{v.x - b.x, v.y - b.y, v.z - b.z} }

// mul 职责：缩放向量。使用：投影偏移。边界：保持单精度。
func (v vec) mul(k float32) vec { return vec{v.x * k, v.y * k, v.z * k} }

// dot 职责：求投影积。使用：长度和夹角计算。边界：保持单精度。
func (v vec) dot(b vec) float32 { return v.x*b.x + v.y*b.y + v.z*b.z }

// cross 职责：求法向。使用：构造切平面。边界：右手系。
func (v vec) cross(b vec) vec { return vec{v.y*b.z - v.z*b.y, v.z*b.x - v.x*b.z, v.x*b.y - v.y*b.x} }

// sq 职责：求平方长度。使用：避免距离开方。边界：不调整误差。
func (v vec) sq() float32 { return v.dot(v) }

// unit 职责：单位化。使用：球面方向计算。边界：近零时返回零向量。
func (v vec) unit() vec {
	m := sqrt32(v.sq())
	if m <= 1e-10 {
		return vec{}
	}
	return vec{v.x / m, v.y / m, v.z / m}
}

// slerp 职责：球面插值。使用：构建行星网格。边界：点积先限幅。
func (v vec) slerp(b vec, t float32, wasm bool) vec {
	d := clamp(v.dot(b), -1, 1)
	if wasm {
		sn, cs := gridTrig(gridAcos(d) * t)
		return v.mul(cs).add(b.sub(v.mul(d)).unit().mul(sn))
	}
	theta := float32(math.Acos(float64(d))) * t
	return v.mul(float32(math.Cos(float64(theta)))).add(b.sub(v.mul(d)).unit().mul(float32(math.Sin(float64(theta)))))
}
