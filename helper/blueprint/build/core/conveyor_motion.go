package build

// 文件职责：统一传送带在平面和高度上的动作定义与软代价。
// 使用：求路逐步推进、接驳比较和完整带链复核共用；边界：只读几何，不依赖候选策略，不替代碰撞、接线或产能验收。

import "math"

// conveyorMotion 职责：汇总有序带链的动作次数；使用：完整路径比较和解释代价；边界：紧弯和水平折返均已包含在转弯总数内。
type conveyorMotion struct {
	Turns, TightTurns, Reversals, NarrowReturns int
	Lifts, LiftReversals                        int
	// eighths 以八分之一平面格累计，避免不同分段顺序改变软代价。
	eighths int
}

// penalty 职责：返回与水平行进一格同量纲的附加代价；使用：与原路程相加；边界：不计路长和每层垂直距离。
func (m conveyorMotion) penalty() float64 { return float64(m.eighths) / 8 }

// conveyorBearing 职责：保留下一步仍会用到的有限历史；使用：跨前缀、主路和接入口推进；边界：零值表示未知来向，分数接驳按实际平面距离消耗余量。
type conveyorBearing struct {
	turnRemaining, liftRemaining float64
	previous                     uint8 // 上一折的入向。仅保留两个直角可能合成的回头弯。
	heading                      uint8 // 1 至 8 从正 X 开始逆时针，0 表示没有平面来向。
	lift                         int8  // 最近的有效升降符号，上坡两格或下坡四格后清零。
	climbing                     bool  // 连续同向升降只在起段计一次。
}

// conveyorMotionEpsilon 职责：过滤重复节点和浮点残差；使用：仅判动作；边界：不参与实体判定。
const conveyorMotionEpsilon = 1e-6

// conveyorFallMemory 职责：在短距离下降后记住前一次落层。使用：四格内重新爬升通常比跨过相邻障碍多一次起落；边界：短桥的正常下降仍使用两格判断。
const conveyorFallMemory = 4

// conveyorDipExtra 职责：提高短距离内下降后重新上坡的成本。使用：以八分格同时计入实际动作和支配差值上界。边界：只影响择优，保留必要的低层穿越。
const conveyorDipExtra = 8

// conveyorReturnExtra 职责：区分平移换道和两个同向直角形成的窄回头弯。
// 使用：累计实际平面长度不超过两格的夹段，升降不形成转向。边界：已有地形和接驳限制优先。
const conveyorReturnExtra = 24

// conveyorHeading 职责：将平面位移投影到最近的 45 度方向；使用：斜接驳与主路采用同一扇区；边界：纯竖直移动继承原平面方向。
func conveyorHeading(dx, dy float64) uint8 {
	const tangent = math.Sqrt2 - 1
	ax, ay := math.Abs(dx), math.Abs(dy)
	switch {
	case max(ax, ay) <= conveyorMotionEpsilon:
		return 0
	case ay <= ax*tangent:
		if dx > 0 {
			return 1
		}
		return 5
	case ax <= ay*tangent:
		if dy > 0 {
			return 3
		}
		return 7
	case dx > 0:
		if dy > 0 {
			return 2
		}
		return 8
	case dy > 0:
		return 4
	default:
		return 6
	}
}

// advance 职责：沿真实物流方向推进，返回本步增加的八分格；使用：搜索传 nil 可省去统计；边界：同一顶点同时变高和转弯时分别计费，重复点不打断直行。
func (s *conveyorBearing) advance(from, to vector, totals *conveyorMotion) int {
	dx, dy, dz := to.x-from.x, to.y-from.y, to.z-from.z
	next := conveyorHeading(dx, dy)
	eighths := 0
	span := 0.
	if next != 0 {
		span = math.Abs(dx) + math.Abs(dy)
		if dx != 0 && dy != 0 {
			span = math.Hypot(dx, dy)
		}
		if s.heading != 0 && next != s.heading {
			angle := (next - s.heading) & 7
			angle = min(angle, 8-angle)
			// 45、90、135、180 度分别计 3、6、18、40 个八分格。
			eighths = [...]int{0, 3, 6, 18, 40}[angle]
			tight := s.turnRemaining > conveyorMotionEpsilon
			if tight {
				eighths += 12
			}
			if totals != nil {
				totals.Turns++
				if tight {
					totals.TightTurns++
				}
				if angle == 4 {
					totals.Reversals++
				}
			}
			if s.previous != 0 && (s.previous-next)&7 == 4 {
				eighths += conveyorReturnExtra
				if totals != nil {
					totals.NarrowReturns++
				}
			}
			if angle == 2 {
				s.previous = s.heading
			} else {
				s.previous = 0
			}
			s.turnRemaining = 2
		}
		s.heading = next
		if s.previous != 0 && span > s.turnRemaining+conveyorMotionEpsilon {
			s.previous = 0
		}
		s.turnRemaining = max(0, s.turnRemaining-span)
	}
	if math.Abs(dz) > conveyorMotionEpsilon {
		sign := int8(1)
		if dz < 0 {
			sign = -1
		}
		if !s.climbing || s.lift != sign {
			eighths += 4
			reverse := s.lift != 0 && s.lift != sign
			if reverse {
				eighths += 8
				if sign > 0 {
					eighths += conveyorDipExtra
				}
			}
			if totals != nil {
				totals.Lifts++
				// 诊断计数沿用原有两格尺度，四格记忆仅参与搜索和软成本。
				if reverse && (s.lift > 0 || s.liftRemaining > conveyorFallMemory-2+conveyorMotionEpsilon) {
					totals.LiftReversals++
				}
			}
		}
		s.lift, s.liftRemaining, s.climbing = sign, 2, true
		if sign < 0 {
			s.liftRemaining = conveyorFallMemory
		}
	} else if next != 0 && s.lift != 0 {
		s.climbing = false
		s.liftRemaining -= span
		if s.liftRemaining <= conveyorMotionEpsilon {
			s.lift, s.liftRemaining = 0, 0
		}
	}
	if totals != nil {
		totals.eighths += eighths
	}
	return eighths
}

// measureConveyorMotion 职责：从首点起计算整条有向折线；使用：候选评分与独立验收；边界：空链、单点和重合点均不产生动作。
func measureConveyorMotion(points []vector) conveyorMotion {
	var state conveyorBearing
	var totals conveyorMotion
	for i := 1; i < len(points); i++ {
		state.advance(points[i-1], points[i], &totals)
	}
	return totals
}
