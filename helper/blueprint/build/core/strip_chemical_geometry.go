package build

// 文件职责：解析化工建筑朝向和带端点。使用：为六机条带生成装配坐标与连接信息。边界：使用实际模型范围，不修改配方。

import (
	"math"
	"slices"
)

func stripChemicalBox(model machineDirectPrototype, turn int) (lo, hi vector) {
	lo.x, lo.y, hi.x, hi.y = math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, box := range model.boxes[turn] {
		a, c := box.Bounds()
		lo.x, lo.y = min(lo.x, a[0]/planarGridLength), min(lo.y, a[2]/planarGridLength)
		hi.x, hi.y = max(hi.x, c[0]/planarGridLength), max(hi.y, c[2]/planarGridLength)
	}
	return
}

func stripChemicalFace(model machineDirectPrototype, turn, side int) []rackSlot {
	var face []rackSlot
	for index, slot := range model.slots[turn] {
		if slot.dx*float64(side) > .99 && math.Abs(slot.dy) < .03 {
			face = append(face, rackSlot{index, slot})
		}
	}
	slices.SortFunc(face, func(a, c rackSlot) int {
		if a.y < c.y {
			return -1
		}
		if a.y > c.y {
			return 1
		}
		return 0
	})
	return face
}

func (b *builder) stripChemicalTrack(x float64, anchors []float64) []*placed {
	points := []vector{{x: x, y: anchors[0]}}
	for i, end := range anchors[1:] {
		begin := anchors[i]
		if end-begin < 1e-7 {
			continue
		}
		n := int(math.Ceil((end - begin) / stripChemicalBeltStep))
		for j := 1; j <= n; j++ {
			points = append(points, vector{x: x, y: begin + float64(j)/float64(n)*(end-begin)})
		}
	}
	return b.byPath(points)
}

func (b *builder) stripChemicalPort(track []*placed, item int, rate materialRate, input bool) stripPort {
	tip, inner := track[0], track[1]
	if !input {
		tip, inner = track[len(track)-1], track[len(track)-2]
	}
	tip.record.Parameters = []int32{int32(item), beltRateLabel(rate)}
	return stripPort{owner: b.owner, item: item, input: input, rate: rate, tip: tip, inner: inner}
}
