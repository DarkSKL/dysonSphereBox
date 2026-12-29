package build

// 文件职责：为可跨层的双折通道规划首末坡段，避免竖向挤在转角产生独立带相交。
// 使用：只处理已通过初步检验的直连几何候选。边界：不移动实物端口，不改装配后的实体和索引。

import "math"

// aisleRampAlternative 职责：在穿带的一侧将高度变化分摊到相邻主直段。
// 使用：双折高架确定平面轴线以后比较一次。边界：原平台过短、碰撞或代价未降低均保留原方案。
// 逻辑流：1. 识别实际穿带的一侧 => 2. 保留平面端点和平台方向 => 3. 复查真实净空与全链代价。
func (env *transportEnvironment) aisleRampAlternative(source, target *placed, best, trial []vector, intent *conveyorIntent, bestCost float64) []vector {
	c := intent.occupancy
	if c == nil || len(best) < 3 || best[0].z <= 0 || best[len(best)-2].z <= 0 {
		return nil
	}
	first := c.segment(source.a, best[0]) >= conveyorCrossCost
	last := c.segment(best[len(best)-2], target.a) >= conveyorCrossCost
	if !first && !last {
		return nil
	}
	left, right := 0, len(best)-2
	for left < right && best[left+1].z > best[left].z {
		left++
	}
	for right > left && best[right-1].z > best[right].z {
		right--
	}
	u, v := best[left], best[right]
	top := u.z
	run := math.Abs(u.x-v.x) + math.Abs(u.y-v.y)
	if left >= right || top != v.z || u.x != v.x && u.y != v.y || run <= 2*top {
		return nil
	}
	// 每层占一格水平距离。允许陡坡时不增加平台高度，转点先沿外伸方向到达原轴，再沿主轴爬坡。
	dx, dy := (v.x-u.x)*top/run, (v.y-u.y)*top/run
	if first {
		u.z = source.a.z
	}
	if last {
		v.z = target.a.z
	}
	trial = append(trial, source.a)
	trial = env.appendRailSegment(trial, u)
	if first {
		trial = env.appendRailSegment(trial, vector{u.x + dx, u.y + dy, top})
	}
	if last {
		trial = env.appendRailSegment(trial, vector{v.x - dx, v.y - dy, top})
	}
	trial = env.appendRailSegment(trial, v)
	trial = env.appendRailSegment(trial, target.a)
	if c.cost(trial) >= conveyorCrossCost || env.transportPathCost(trial)+intent.complete(trial, -1) >= bestCost || !env.denseLongBeltCandidateClear(trial, source, target) {
		return nil
	}
	return trial[1:]
}
