package industryplan

// 文件职责：按原版恒星、行星和卫星的层级求整轨道中心距包络。使用：物流派遣分支。
// 边界：选址仍可用快照距离排序；这里只提供范围，不决定船时、能量或是否启用曲速。

import "math"

// PlanetOrbit 职责：保存只读的天体公转半径区间。使用：同一快照内比较航线两端。
// 边界：全部坐标和区间均用游戏米，主行星的 Lunar 区间为零。
type PlanetOrbit struct {
	StarCenter [3]float64 // 恒星中心的固定世界坐标。
	PrimaryID  int64      // 主行星 ID，卫星取所属母行星 ID。
	Stellar    [2]float64 // 主行星相对恒星的最小、最大半径。
	Lunar      [2]float64 // 卫星相对主行星的最小、最大半径。
}

// validOrbit 只接受原版单层卫星关系；零坐标的出生恒星有效，缺失证据由空指针区分。
func validOrbit(p Planet) bool {
	o := p.Orbit
	if p.ID <= 0 || p.StarID <= 0 || o == nil || o.PrimaryID <= 0 {
		return false
	}
	for _, x := range o.StarCenter {
		if !finite(x) {
			return false
		}
	}
	positive := func(r [2]float64) bool { return r[0] > 0 && r[1] >= r[0] && finite(r[1]) }
	return positive(o.Stellar) && (p.ID == o.PrimaryID && o.Lunar == [2]float64{} ||
		p.ID != o.PrimaryID && positive(o.Lunar))
}

// OrbitCenterBounds 职责：求两颗星球在任意共同游戏时刻的中心距保守区间，单位为游戏米。
// 使用：供派遣取舍检查跨门槛情形，另加两端物理半径后才是派遣距离。
// 边界：不保证区间两端能到达，不代表移动目标的实际飞行轨迹。无轨道证据返回 false。
// 逻辑流：先消去共享的母行星位移，再把剩余独立段的模长作三角与反三角估计。
func OrbitCenterBounds(a, b Planet) (lower, upper float64, ok bool) {
	if !validOrbit(a) || !validOrbit(b) {
		return 0, 0, false
	}
	if a.ID > b.ID {
		a, b = b, a
	}
	x, y := a.Orbit, b.Orbit
	if a.StarID == b.StarID && x.StarCenter != y.StarCenter ||
		x.PrimaryID == y.PrimaryID && (a.StarID != b.StarID || x.Stellar != y.Stellar) {
		return 0, 0, false
	}
	if a.ID == b.ID {
		return 0, 0, a.StarID == b.StarID && *x == *y
	}
	var terms [5][2]float64
	if a.StarID != b.StarID {
		dx := x.StarCenter[0] - y.StarCenter[0]
		dy := x.StarCenter[1] - y.StarCenter[1]
		dz := x.StarCenter[2] - y.StarCenter[2]
		d := math.Hypot(math.Hypot(dx, dy), dz)
		if !(d > 0 && finite(d)) {
			return 0, 0, false
		}
		terms[0] = [2]float64{d, d}
	}
	if x.PrimaryID != y.PrimaryID {
		terms[1], terms[2] = x.Stellar, y.Stellar
	}
	terms[3], terms[4] = x.Lunar, y.Lunar
	for _, r := range terms {
		upper += r[1]
	}
	for _, r := range terms {
		lower = max(lower, r[0]-(upper-r[1]))
	}
	// 保存时先叠加父行星位移，再换算为米并加上恒星坐标。即使共母星，
	// 大坐标上两端各自的舍入误差仍须保留。取参与坐标量级的 64 个双精度单位。
	scale := max(upper, x.Stellar[1], y.Stellar[1])
	for i := range x.StarCenter {
		scale = max(scale, math.Abs(x.StarCenter[i]), math.Abs(y.StarCenter[i]))
	}
	padding := math.Ldexp(scale, -46)
	if !finite(upper + padding) {
		return 0, 0, false
	}
	return max(0., lower-padding), upper + padding, true
}
