package build

// 文件职责：按模型宽度和分拣器锚点调整上游机架。使用：组装原料条带的实际进出料端点。边界：喷涂条件仍控制实体喷涂机与带上连接。

import (
	"math"
)

// narrowStripSmelters 职责：按实际模型宽度调整炉距。使用：保留分拣器锚点偏移。边界：中间带点跟随相邻锚点。
func (b *builder) narrowStripSmelters(l *line) error {
	protos, err := b.machineDirectPrototypes([]int{l.info.MachineID})
	if err != nil {
		return err
	}
	yaw := int(l.machines[0].record.Yaw) / 90
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, box := range protos[0].boxes[yaw%4] {
		a, c := box.Bounds()
		lo, hi = min(lo, a[0]), max(hi, c[0])
	}
	pitch := math.Ceil(((hi-lo)/planarGridLength+0.43)*4) / 4
	original := math.Inf(1)
	for _, m := range l.machines[1:] {
		if step := m.a.x - l.machines[0].a.x; step > 1e-6 {
			original = min(original, step)
		}
	}
	if !finitePositive(pitch) || pitch >= original {
		return nil
	}
	offset := map[*placed]float64{}
	start := l.machines[0].a.x
	for _, m := range l.machines {
		col := math.Round((m.a.x - start) / original)
		dx := col * (pitch - original)
		offset[m] = dx
		m.a.x += dx
		m.b.x += dx
	}
	anchors := map[*placed]float64{}
	for _, p := range b.all {
		if p.record.ItemID < 2011 || p.record.ItemID > 2014 {
			continue
		}
		dx, ok := offset[p.input]
		belt := p.output
		if !ok {
			dx, ok = offset[p.output]
			belt = p.input
		}
		if !ok || belt == nil {
			return stripSourceError("熔炉臂缺少真实轨锚")
		}
		if prev, shared := anchors[belt]; shared && prev != dx {
			return stripSourceError("不同熔炉列引用同一带锚")
		}
		anchors[belt] = dx
		p.a.x += dx
		p.b.x += dx
	}
	for _, track := range [][]*placed{l.inputs[0], l.outputs[0]} {
		last, delta := 0, 0.
		for i, p := range track {
			move, ok := anchors[p]
			if !ok {
				continue
			}
			if i > last {
				a, c := track[last].a.x, p.a.x
				if c+move <= a+delta {
					return stripSourceError("压缩后轨锚发生逆序")
				}
				for j := last; j < i; j++ {
					jump := delta + (track[j].a.x-a)/(c-a)*(move-delta)
					track[j].a.x += jump
					track[j].b.x += jump
				}
			}
			last, delta = i, move
		}
		for _, p := range track[last:] {
			p.a.x += delta
			p.b.x += delta
		}
	}
	return nil
}

func (b *builder) finishStripSourceRack(s stripSourceStage, l *line, coated, shortOutlet bool) (stripSourceRack, error) {
	var result stripSourceRack
	if len(l.machines) != s.count || len(l.inputs) != 1 || len(l.outputs) != len(s.outputs) {
		return result, stripSourceError("局部机器轨缺失")
	}
	used := map[*placed]bool{}
	for _, p := range b.all {
		if p.record.ItemID >= 2011 && p.record.ItemID <= 2014 {
			used[p.input], used[p.output] = true, true
		}
	}
	keep := map[*placed]bool{}
	raw := l.inputs[0]
	first, last := -1, -1
	for i, p := range raw {
		if used[p] {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 1 {
		return result, stripSourceError("真实取料口缺少相邻带")
	}
	begin := first - 1
	if coated {
		if first < 3 {
			return result, stripSourceError("真实取料前缺少直线喷涂段")
		}
		coat := first - 2
		for coat > 1 && raw[first].a.x-raw[coat].a.x < 2.2 {
			coat--
		}
		begin = coat - 1
		host := raw[coat]
		c := b.make(2313, host.a.x, host.a.y, 0)
		c.record.OutputToSlot, c.record.InputFromSlot, c.record.OutputFromSlot, c.record.InputToSlot = 14, 15, 15, 14
		l.coaters = []*placed{c}
	}
	l.inputs[0] = raw[begin : last+1]
	l.inputs[0][len(l.inputs[0])-1].output = nil
	for _, p := range l.inputs[0] {
		keep[p] = true
	}
	in := l.inputs[0]
	in[0].record.Parameters = []int32{int32(s.recipe.Items[0]), beltRateLabel(s.raw)}
	result.unit.ports = append(result.unit.ports, stripPort{owner: s.owner, item: s.recipe.Items[0], input: true, rate: s.raw, tip: in[0], inner: in[1]})
	for i, track := range l.outputs {
		first, last := -1, -1
		for j, p := range track {
			if used[p] {
				if first < 0 {
					first = j
				}
				last = j
			}
		}
		if first < 0 {
			return result, stripSourceError("产物没有实际出料臂")
		}
		end := last + 2
		if shortOutlet && last > first {
			end = last + 1
		}
		track = track[first:min(len(track), end)]
		if len(track) < 2 {
			return result, stripSourceError("产物端缺少内侧带")
		}
		for _, p := range track {
			keep[p] = true
		}
		tip, inner := track[len(track)-1], track[len(track)-2]
		tip.output = nil
		tip.record.Parameters = []int32{int32(s.recipe.Results[i]), beltRateLabel(s.outputs[i])}
		l.outputs[i] = track
		result.unit.ports = append(result.unit.ports, stripPort{owner: s.owner, item: s.recipe.Results[i], rate: s.outputs[i], tip: tip, inner: inner})
	}
	l.output = l.outputs[0]
	for _, p := range b.all {
		if !surfaceIsBelt(p.record.ItemID) || keep[p] {
			result.unit.entities = append(result.unit.entities, p)
		}
	}
	l.all = result.unit.entities
	if err := validateLineSprayOrder(l); err != nil {
		return result, err
	}
	if err := validateLineMachineInserters(l, b.setting); err != nil {
		return result, err
	}
	result.line = l
	return result, nil
}
