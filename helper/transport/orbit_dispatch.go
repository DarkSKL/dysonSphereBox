package transport

// 文件职责：把原版静态航程模型用于整段轨道距离，固定原有的曲速补给类别。
// 使用：单航线按可能的最慢去程与返程分别留船时。边界：不模拟飞行中的追踪、绕障和排队。

import (
	"fmt"
	"math"
)

// OrbitDispatchTimes 职责：给出轨道区间内往返秒数、去程秒数、单次派遣扣电 MJ 的保守值。
// 使用：前两个参数是中心距区间，其后是两端球体半径，全部为游戏米。曲速类别已由原方案确定。
// 边界：只核单条航线。多航向共塔的阈值交集、实物射程与补给库存另验，不改请求。
func (profile VesselProfile) OrbitDispatchTimes(lo, hi, fromRadius, toRadius float64, warped bool) (round, outbound, energyMJ float64, err error) {
	if !(lo >= 0 && hi >= lo && hi > 0 && fromRadius > 0 && toRadius > 0) ||
		math.IsInf(hi+fromRadius+toRadius, 0) {
		return 0, 0, 0, fmt.Errorf("轨道中心距或天体半径无效")
	}
	sail, warp := float32(profile.CruiseSpeed), float32(profile.WarpSpeed)
	if !(sail > 0 && warp >= 0) || math.IsInf(float64(sail), 0) || math.IsInf(float64(warp), 0) {
		return 0, 0, 0, fmt.Errorf("物流航速超出原版单精度范围")
	}
	// DetermineDispatch 在等于阈值时允许曲速，扣电附加费却要求严格大于。
	// 按所属类别取最不利的合法调档。不同航向合并后，实际收费不会超过该值。
	if warped {
		if !(profile.WarpDistance >= 20000 && profile.WarpDistance <= math.MaxInt32 && warp > sail+1) {
			return 0, 0, 0, fmt.Errorf("原航线要求曲速，但有效速度或启用距离不支持")
		}
		if lo+fromRadius+toRadius < 20000 {
			return 0, 0, 0, fmt.Errorf("最近派遣距离 %.6f 米低于原版曲速门槛下限 20000 米，无法保证全轨道曲速", lo+fromRadius+toRadius)
		}
		profile.WarpDistance = 20000
	} else {
		if hi+fromRadius+toRadius >= math.MaxInt32 {
			return 0, 0, 0, fmt.Errorf("最远派遣距离 %.6f 米无法严格低于原版可写的曲速门槛，不能保持非曲速", hi+fromRadius+toRadius)
		}
		profile.WarpDistance = math.MaxInt32
	}
	_, _, switched, energyMJ, err := profile.VesselDispatchTimes(hi, fromRadius, toRadius)
	if err != nil {
		return 0, 0, 0, err
	}
	if switched != warped {
		return 0, 0, 0, fmt.Errorf("最远航程未能保持原曲速类别")
	}
	var total float64
	for _, outward := range []bool{true, false} {
		ticks, used := vesselSingleTripTicks(hi, sail, warp, warped, outward)
		if used != warped {
			return 0, 0, 0, fmt.Errorf("去回程无法同时保持原曲速类别")
		}
		if warped {
			// 发船判据满足不代表飞行距离能容纳离站和进站两段。最近中心距也必须
			// 对两个方向各自成立；两端的离站速度不同，不能只检查单个方向。
			if _, active := vesselSingleTripTicks(lo, sail, warp, true, outward); !active {
				return 0, 0, 0, fmt.Errorf("最近中心距 %.6f 米不足以保证去回程都能进入曲速飞行", lo)
			}
			// 曲速段 w=min(2d,上限)，过渡距离 L=a*w+b，起降距离之和为 K。
			// (d-K)/L 与 (d-K-L)/(w+sail) 在两段内均递增，且在 w 饱和处连续。
			// 过渡函数在比例 1 时恰好为 80 帧，后段从 80 帧起算，故取最远端。
		} else {
			// 巡航、仅加减速、未到离站速度三段内对距离单调；切换点分别截帧，
			// 不假设拼接处仍单调。两个严格大于分支均在等号处取得左段末值。
			for _, d := range cruiseBreaks(sail, outward) {
				if d > 0 && d >= lo && d < hi {
					t, _ := vesselSingleTripTicks(d, sail, warp, false, outward)
					ticks = max(ticks, t)
				}
			}
		}
		if !(ticks > 0) || math.IsInf(ticks, 0) {
			return 0, 0, 0, fmt.Errorf("原版单程船时无效")
		}
		if outward {
			outbound = ticks / 60
		}
		total += ticks
	}
	round = total/60 + profile.TurnaroundSeconds
	if !(round >= outbound) || math.IsInf(round, 0) {
		return 0, 0, 0, fmt.Errorf("整轨道往返船时超出范围")
	}
	return round, outbound, energyMJ, nil
}

// cruiseBreaks 仅还原 vesselSingleTripTicks 的两个分支判据，保留原版 Single 的运算顺序。
// 边界：返回的是中心距而非派遣距离，两个方向各用自己的起飞半径系数。
func cruiseBreaks(sail float32, outward bool) [2]float64 {
	ratio := sail / 600
	scale := float32(math.Pow(float64(ratio), float64(float32(.4))))
	flight := scale
	if flight > 1 {
		flight = float32(math.Log(float64(flight))) + 1
	}
	factor := float32(.5)
	if outward {
		factor = 2
	}
	launch := float32(math.Sqrt(float64(factor * 200 * (sail * .03))))
	accel := sail * .12 * flight
	ramp := (sail + launch) * (sail - launch) / accel * .5
	braking := float32(.382) * flight
	dock := float32(.15)*min(ratio, 500) + 6*scale
	return [2]float64{float64((launch - dock) / braking), float64(ramp + (sail-dock)/braking)}
}
