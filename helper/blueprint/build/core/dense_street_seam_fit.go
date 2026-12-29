package build

// 文件职责：为已排成一行的容量组分配互不重叠的低轨端点。
// 使用：整行完成、暴露外接端口之前。边界：仅调整独立直轨的端点，不删节点、不移动分拣器或改变实际取货目标。

import (
	"context"
	"math"
)

// denseStreetEnd 职责：指向同一低轨的端点和内侧相邻带节。使用：约束端点内收幅度。边界：只保留两端同层的机排直轨。
type denseStreetEnd struct{ outer, inner *placed }

// denseStreetEndShifts 职责：按机排方向比较相邻容量组的同高直轨端部。
// 使用：内收两侧自然端，使接缝恢复原节点净距。边界：仅沿原轴移动两个端点，折排、错层和取放空间不足的轨道保持原位。
func denseStreetEndShifts(s *denseStreet) map[*placed]float64 {
	var moved map[*placed]float64
	// 低轨只在直线段内分组，每个容量段最多三条。按几何顺序识别两端，不按物流方向猜测。
	var prior [3]denseStreetEnd
	count := 0
	for i, seam := range s.seams {
		if i == 0 || seam.street != s.seams[i-1].street {
			count = 0
		}
		var next [3]denseStreetEnd
		size := 0
		l := s.groups[seam.group]
		for _, rows := range [][][]*placed{l.inputs, l.outputs} {
			for _, track := range rows {
				if len(track) < 3 {
					continue
				}
				if size >= len(next) {
					return nil
				}
				last := len(track) - 1
				left, right := denseStreetEnd{track[0], track[1]}, denseStreetEnd{track[last], track[last-1]}
				if left.outer.a.x > right.outer.a.x {
					left, right = right, left
				}
				next[size] = right
				size++
				for _, end := range prior[:count] {
					if delta := denseStreetEndRetraction(end, left); delta > 0 {
						if moved == nil {
							moved = make(map[*placed]float64)
						}
						moved[end.outer], moved[left.outer] = -delta, delta
						break
					}
				}
			}
		}
		prior, count = next, size
	}
	return moved
}

// denseStreetEndRetraction 职责：求一处同高接缝所需的对称内收量。使用：已有两端相互穿插且都能保留足够带长时。
// 边界：净距增加5毫米以覆盖编码坐标的舍入误差，真实米制距离仍须复验。
func denseStreetEndRetraction(before, after denseStreetEnd) float64 {
	x, y := before.outer.a, after.outer.a
	if x.x-y.x < 1e-6 {
		return 0
	}
	for _, p := range [...]vector{y, before.inner.a, after.inner.a} {
		if math.Abs(p.y-x.y) > 1e-6 || math.Abs(p.z-x.z) > 1e-6 {
			return 0
		}
	}
	minGap := (denseRouteNodeClearance + .005) / planarGridLength
	delta := (x.x - y.x + minGap) / 2
	if x.x-delta-before.inner.a.x < minGap || after.inner.a.x-y.x-delta < minGap {
		return 0
	}
	return delta
}

// denseStreetPose 职责：保留一次试摆可能改变的带节与臂字段。使用：验证失败时原样恢复。边界：本轮不改变槽位、方向、轨道成员或取放目标。
type denseStreetPose struct {
	node, input, output *placed
	x, otherX           float64
	relative            vector
	inOffset, outOffset int8
}

// fitDenseStreetSeams 职责：在预排组间收回彼此重叠的独立直轨端点，并重验所有货点、实体和带段。
// 使用：接入外部运输链前对真实端点重合的各组尝试一次。边界：不改变容量、机器、槽位、流向或端口身份，若任一条件失败恢复原始排法。
func (b *builder) fitDenseStreetSeams(ctx context.Context, s *denseStreet, check *contourMeasurement) {
	if len(s.seams) < 2 {
		return
	}
	moved := denseStreetEndShifts(s)
	if len(moved) == 0 {
		return
	}
	var before []denseStreetPose
	for _, p := range b.all {
		delta, shifted := moved[p]
		if !shifted && !p.densityCargo.enabled {
			continue
		}
		before = append(before, denseStreetPose{p, p.input, p.output, p.a.x, p.b.x, p.densityCargo.relative, p.record.InputOffset, p.record.OutputOffset})
		if shifted {
			p.a.x += delta
			p.b.x += delta
		} else {
			anchor := p.input
			if p.densityCargo.output {
				anchor = p.output
			}
			p.densityCargo.relative.x -= moved[anchor]
		}
	}
	restore := func() {
		for _, v := range before {
			p := v.node
			p.a.x, p.b.x = v.x, v.otherX
			p.input, p.output = v.input, v.output
			p.record.InputOffset, p.record.OutputOffset = v.inOffset, v.outOffset
			p.densityCargo.relative = v.relative
		}
	}
	// 两侧端点均可能移动，不能沿用原接缝索引。
	cells := make(denseStreetNodeIndex)
	for _, seam := range s.seams {
		active := s.groups[seam.group].all
		if cells.checkSeparation(active) != nil {
			restore()
			return
		}
		cells.register(active)
	}
	if b.validateDenseStreetCore(ctx, check) != nil {
		restore()
	}
}
