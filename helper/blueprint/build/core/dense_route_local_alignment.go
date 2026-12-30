package build

// 文件职责：将限坡局部图中无法沿单轴回到主网格的小数端口按两次正交移动对齐。
// 使用：复用原有局部接驳的逐点守卫、编号和候选预算。边界：不改变已落位实体、半格搜索空间和主路步进。

import "math"

// denseAxisLandings 职责：保存一个半格位置附近的可用整数坐标。使用：一维相位预计算。边界：最多保留原有邻格范围内三个值。
type denseAxisLandings struct {
	values [3]float64
	count  int
}

// denseLocalAlignment 职责：把端口相位映射为各半格到整数网格的正交接入点。
// 使用：同一端口的全部路径复用。边界：只保存坐标，不缓存几何、预留或接头许可。
type denseLocalAlignment struct {
	x, y      [2*denseLocalPortalHalfXY + 1]denseAxisLandings
	low, high float64
}

// planDenseLocalAlignment 职责：识别两个轴均不能直接接回主网格的真实端头，按原生相位给出对齐坐标。
// 使用：首次读取端口时计算。边界：原单段允许约两度浮动，可能直接对齐的端头保留原算法。
// 逻辑流：1. 求端口与最近半格的偏差 => 2. 仅在两个轴均超过单跳最大容差时接管 => 3. 按局部边界筛出每个半格可转入的整数线。
func planDenseLocalAlignment(origin vector, limited bool) *denseLocalAlignment {
	// 每个中间点由端头平移整数个半格得到。末跳终点是最近整数及其两邻格，每轴偏移至多 1.5 格。
	if !limited || math.Abs(origin.x-math.Round(2*origin.x)/2) <= 1.5*conveyorAxisTolerance+conveyorMotionEpsilon ||
		math.Abs(origin.y-math.Round(2*origin.y)/2) <= 1.5*conveyorAxisTolerance+conveyorMotionEpsilon {
		return nil
	}
	plan := &denseLocalAlignment{low: max(0., origin.z-denseLocalPortalHalfDown*.5), high: min(float64(transportMaxHeight), origin.z+denseLocalPortalHalfUp*.5)}
	fill := func(v float64, axis []denseAxisLandings) {
		for i := range axis {
			center := math.Round(v + float64(i-denseLocalPortalHalfXY)*.5)
			for _, target := range [3]float64{center, center - 1, center + 1} {
				if math.Abs(target-v) > denseLocalPortalHalfXY*.5 {
					continue
				}
				slot := &axis[i]
				slot.values[slot.count] = target
				slot.count++
			}
		}
	}
	fill(origin.x, plan.x[:])
	fill(origin.y, plan.y[:])
	return plan
}

// offer 职责：以同纬后同经、同经后同纬两种次序构造真实带节点。使用：局部短链只剩两轴尚需对齐时。
// 边界：每个折点和接入口都计入八点上限。端口许可深度、真实碰撞、自距、禁止折返与最终候选筛选沿用调用方。
func (plan *denseLocalAlignment) offer(s *denseLocalPortalState, clear func(*denseLocalPortalState, vector) uint32, extend func(denseLocalPortalState, vector, uint32) denseLocalPortalState, keep func(denseLocalPortalState)) {
	if s.key.count+2 > denseLocalPortalNodes {
		return
	}
	last := s.key.points[s.key.count-1]
	xs := &plan.x[denseLocalPortalHalfXY+s.cell.x]
	ys := &plan.y[denseLocalPortalHalfXY+s.cell.y]
	low := max(plan.low, last.z-.5)
	high := min(plan.high, math.Ceil(last.z)+1)
	for _, firstX := range [2]bool{true, false} {
		first, second := xs, ys
		if !firstX {
			first, second = ys, xs
		}
		for _, axis := range first.values[:first.count] {
			elbow := last
			if firstX {
				elbow.x = axis
			} else {
				elbow.y = axis
			}
			// 先试平移，再试沿该轴直接接到主路半层。两段都经原有坡度、跨度和真实许可复核。
			for i, z := range [4]float64{last.z, math.Round(2*last.z) / 2, math.Round(2*last.z+1) / 2, math.Round(2*last.z-1) / 2} {
				if i == 1 && z == last.z || z < low || z > high {
					continue
				}
				elbow.z = z
				id := clear(s, elbow)
				if id == 0 {
					continue
				}
				mid := extend(*s, elbow, id)
				for _, end := range second.values[:second.count] {
					landing := elbow
					if firstX {
						landing.y = end
					} else {
						landing.x = end
					}
					for z2 := math.Ceil(2*low) / 2; z2 <= high; z2 += .5 {
						landing.z = z2
						if id := clear(&mid, landing); id != 0 {
							keep(extend(mid, landing, id))
						}
					}
				}
			}
		}
	}
}
