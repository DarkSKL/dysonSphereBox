package build

// 文件职责：大型限坡机排的连续带中心线检查和正交接角分配。
// 使用：接驳索引按当前候选独占构建，候选通过净空、坡度、终检以后才可提交。
// 边界：保留原始折角，不改变其它候选的装备、搜索范围和容量限制。

// gradePortalCorner 职责：只在平面分数接驳有实际穿线时，为既有直角计算额外中间高度。
// 使用：从端口向外枚举半层网格出口。边界：沿两条轴向直段连续爬坡，高纬按较短一侧计算可用格距。
func (index *denseRoutePortIndex) gradePortalCorner(a, v, p vector) (vector, bool) {
	flat := p
	flat.z = a.z
	if index.crossings.segment(a, v) < conveyorCrossCost && index.crossings.segment(v, flat) < conveyorCrossCost {
		return vector{}, false
	}
	first := conveyorGradeRun(index.polarFrame, a, v)
	second := conveyorGradeRun(index.polarFrame, v, p)
	rise := p.z - a.z
	if first+second < 2*rise || first < conveyorMotionEpsilon || second < conveyorMotionEpsilon || rise <= conveyorMotionEpsilon {
		return vector{}, false
	}
	v.z = min(p.z, a.z+.5*first)
	if !conveyorGradeOK(a, v) || !conveyorGradeOK(v, p) || index.crossings.segment(a, v) >= conveyorCrossCost || index.crossings.segment(v, p) >= conveyorCrossCost {
		return vector{}, false
	}
	return v, true
}

// conveyorTightJoin 职责：给球面经向浮点偏移设置近中心线范围。使用：仅对比带半径十分之一内的交接。
// 边界：更宽的临近仍使用原有普通净距代价。
const conveyorTightJoin = ordinaryBeltRadius / 10

// nearGradeThrough 职责：识别投影稍有错位、但实物中心线几乎穿越的独立坡道。
// 使用：整排工厂的连续边比较。边界：共享端点豁免，计入软代价且不改变建造盒。
func (c *conveyorOccupancy) nearGradeThrough(a, b surfaceBeltSpan) bool {
	p, q, r, s := a.ends[0], a.ends[1], b.ends[0], b.ends[1]
	if p == r || p == s || q == r || q == s {
		return false
	}
	for i := range 3 {
		if max(p[i], q[i])+conveyorTightJoin < min(r[i], s[i]) || max(r[i], s[i])+conveyorTightJoin < min(p[i], q[i]) {
			return false
		}
	}
	for i := range a.ends {
		p, q := a.ends[i], b.ends[i]
		a.ends[i] = c.geometry.world(vector{p[0], p[1], p[2]})
		b.ends[i] = c.geometry.world(vector{q[0], q[1], q[2]})
	}
	return surfaceSpanDistanceSquared(a, b) < conveyorTightJoin*conveyorTightJoin
}
