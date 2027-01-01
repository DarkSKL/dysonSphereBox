package galaxy

// 文件职责：按生成轨道的原始旋转求全相位径向包络。使用：运输线路的整轨道中心距。
// 边界：绕恒星和绕行星的每一段单独计量，不含两端天体的物理半径。

import "math"

// OrbitRadiusMeters 职责：求单段绕行位移长度的上下界。使用：卫星传直接父行星，行星传自身。
// 边界：单位为游戏米，1 游戏 AU 等于 40000 米。沿用 relativePosition 的单精度旋转，不对公转相位采样。
func (p Planet) OrbitRadiusMeters(primary Planet) ([2]float64, bool) {
	if p.ID <= 0 || p.StarID <= 0 || p.ParentPlanetID < 0 || primary.ID <= 0 ||
		primary.ParentPlanetID != 0 || primary.StarID != p.StarID ||
		p.ParentPlanetID == 0 && primary.ID != p.ID ||
		p.ParentPlanetID != 0 && (primary.ID != p.ParentPlanetID || p.ID == primary.ID) {
		return [2]float64{}, false
	}
	rotation := func(body Planet) quaternion {
		return angle(body.OrbitLongitude, true).multiply(angle(body.OrbitInclination, false))
	}
	q := rotation(p)
	if p.ParentPlanetID != 0 {
		q = rotation(primary).multiply(q)
	}
	// 旋转后任意单位半径向量为 u*cos(t)+v*sin(t)。其长度平方的极值是二阶
	// Gram 矩阵的两个特征值，能覆盖单精度四元数并非严格等长的情况。
	u, v := q.rotate(Vector{X: 1}), q.rotate(Vector{Z: 1})
	dot := func(a, b Vector) float64 { return a.X*b.X + a.Y*b.Y + a.Z*b.Z }
	uu, vv, uv := dot(u, u), dot(v, v), dot(u, v)
	middle, spread := (uu+vv)/2, math.Hypot((uu-vv)/2, uv)
	r := 40000 * p.OrbitRadius
	lo := r * min(1., math.Sqrt(middle-spread))
	hi := r * max(1., math.Sqrt(middle+spread))
	if !(lo > 0 && hi >= lo) || math.IsInf(hi, 0) {
		return [2]float64{}, false
	}
	// 两个基向量长度都接近 1，给双精度乘加、三角函数和开方留足向外舍入量。
	// 存档生成和原版单精度旋转在相同种子上仍有厘米级差距。保留多个 float32 末位的余量，
	// 让门槛、扣电和整帧截断不依赖某一份浮点舍入。
	padding := math.Ldexp(hi, -19)
	return [2]float64{lo - padding, hi + padding}, true
}
