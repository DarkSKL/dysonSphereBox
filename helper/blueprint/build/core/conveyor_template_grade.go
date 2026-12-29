package build

// 文件职责：为固定端口间的模板接驳和正交通道分配升降距离。
// 使用：仅在启用坡度限制时生成控制折线，之后沿原流程采样并复核碰撞。
// 边界：只调整两个既定接头之间的自由带，不移动取放点、设备或真实的箱塔槽位。

import "math"

// conveyorTemplateGradeClear 职责：在模板采样前筛除相邻控制点间的过陡带段。
// 使用：调用方没有进入全场寻路时检查控制线。边界：写出前仍要按实际球面方向复核。
func conveyorTemplateGradeClear(points []vector) bool {
	for i := 1; i < len(points); i++ {
		if !conveyorGradeOK(points[i-1], points[i]) {
			return false
		}
	}
	return true
}

// conveyorGradeRun 职责：折算可用于爬坡的水平格数。
// 使用：经向收缩时按两端较窄一侧估计。边界：非球面或换算后更长的格子不放宽每格半层的约束。
func conveyorGradeRun(frame *densePolarFrame, a, c vector) float64 {
	dx, dy := c.x-a.x, c.y-a.y
	if frame != nil && dx != 0 {
		latitude := max(math.Abs(float64(frame.start)+a.y), math.Abs(float64(frame.start)+c.y))
		dx *= min(1., max(0., math.Cos(latitude*math.Pi/500)*200.*float64(frame.longitudeStep)/planarGridLength))
	}
	return math.Hypot(dx, dy)
}

// conveyorGradeCrest 职责：沿平面折线分配上坡、平顶和下坡，转角可落在坡中。
// 使用：连接同高或异高的固定接头。边界：水平长度不足时拒绝当前峰高，不增设竖带。
func conveyorGradeCrest(dst, way []vector, level float64, frame *densePolarFrame) []vector {
	if len(way) < 2 {
		return nil
	}
	a, c := way[0], way[len(way)-1]
	if level < max(a.z, c.z) {
		return nil
	}
	distance := 0.
	for i := 1; i < len(way); i++ {
		distance += conveyorGradeRun(frame, way[i-1], way[i])
	}
	up, down := 2*(level-a.z), distance-2*(level-c.z)
	if distance <= 1e-8 || up > down+1e-8 {
		return nil
	}
	dst = append(dst, a)
	at := 0.
	last := 0.
	for i := 1; i < len(way); i++ {
		u, v := way[i-1], way[i]
		run := conveyorGradeRun(frame, u, v)
		if run <= 1e-8 {
			continue
		}
		end := at + run
		for _, cut := range [...]float64{up, down} {
			// 过近的折点由邻接坡段共同承担，不能在转角重复布置同一带节。
			if cut <= at || cut-last < .35 || end-cut < .35 {
				continue
			}
			f := (cut - at) / run
			dst = append(dst, vector{x: u.x + (v.x-u.x)*f, y: u.y + (v.y-u.y)*f, z: level})
			last = cut
		}
		at = end
		v.z = min(level, a.z+.5*at, c.z+.5*(distance-at))
		dst = append(dst, v)
		last = at
	}
	dst[len(dst)-1] = c
	if len(dst) < 2 || !conveyorTemplateGradeClear(dst) {
		return nil
	}
	return dst
}

// conveyorGradeBends 职责：根据前后可达高度约束模板转点，保留平面转向。
// 使用：只有首末设备固定时调用。边界：水平长度不足时返回空，不更改输入。
func conveyorGradeBends(way []vector, frame *densePolarFrame) []vector {
	if len(way) < 2 {
		return nil
	}
	end := way[len(way)-1]
	out := make([]vector, 1, len(way))
	out[0] = way[0]
	total := 0.
	for _, p := range way[1:] {
		last := out[len(out)-1]
		run := conveyorGradeRun(frame, last, p)
		if run <= 1e-8 {
			continue
		}
		total += run
		out = append(out, p)
	}
	if len(out) < 2 || math.Abs(out[0].z-end.z) > .5*total+1e-8 {
		return nil
	}
	out[len(out)-1] = end
	remaining := total
	for i := 1; i < len(out)-1; i++ {
		run := conveyorGradeRun(frame, out[i-1], out[i])
		remaining -= run
		lo := max(out[i-1].z-.5*run, end.z-.5*remaining)
		hi := min(out[i-1].z+.5*run, end.z+.5*remaining)
		out[i].z = min(hi, max(lo, out[i].z))
	}
	if !conveyorTemplateGradeClear(out) {
		return nil
	}
	return out
}

// conveyorTemplateWay 职责：把固定接头之间的模板折线换算为坡道。
// 使用：在采样前调用。边界：无解时保留原候选交由终检拒绝，避免断开物流引用。
func (b *builder) conveyorTemplateWay(points []vector) []vector {
	if !b.setting.DisableVerticalBelts || conveyorTemplateGradeClear(points) {
		return points
	}
	if line := conveyorGradeBends(points, b.polarFrame); line != nil {
		return line
	}
	return points
}
