package build

// 文件职责：把主路最后一格内的真实分数接头直接接到来向上。
// 使用：拼合未提交的主路与私有后缀时，在完整计价前比较。边界：不移动任何已建节点，不裁切现有合流尾链。

// denseJoinInsideLastStep 职责：避免到达整数格再向原方向折返一小段。
// 使用：join 是主路最后一点兼后缀第一点。边界：新接头必须严格位于原同高正交线段内，保留首末段及所有原有验收。
func (env *transportEnvironment) denseJoinInsideLastStep(points []vector, join int, source, target *placed) []vector {
	if join < 2 || join+2 >= len(points) {
		return points
	}
	a, b, c := points[join-1], points[join], points[join+1]
	if a.z != b.z || b.z != c.z {
		return points
	}
	insideX := a.y == b.y && b.y == c.y && (a.x-c.x)*(b.x-c.x) < 0
	insideY := a.x == b.x && b.x == c.x && (a.y-c.y)*(b.y-c.y) < 0
	if !insideX && !insideY || gradeJoinReturns(points[join-2], a, c) || gradeJoinReturns(a, c, points[join+2]) {
		return points
	}
	delta := env.densePorts.world(a).Sub(env.densePorts.world(c))
	if !denseSpanLengthAllowed(delta.Dot(delta)) || env.densePorts.crossings != nil && env.densePorts.crossings.segment(a, c) != 0 {
		return points
	}
	// 只复制正在比较的新路线，后缀缓存与原候选仍供独立回退。
	trial := make([]vector, 0, len(points)-1)
	trial = append(trial, points[:join]...)
	trial = append(trial, points[join+1:]...)
	if !env.denseLongBeltCandidateClear(trial, source, target) || !env.densePorts.planned && !conveyorSimplePath(trial) {
		return points
	}
	return trial
}
