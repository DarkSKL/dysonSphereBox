package build

// 文件职责：在私有的成品副本上实施并联取料合并，为记录、物流、选区和预览建立同一份连续编号。
// 使用：只消费前一步复算过的提案，随后重新执行几何和全部验收。边界：不改变母图、主体设备、带线和边界接口。

import (
	"slices"

	"DysonSphereBox/helper/blueprint/build/internal/throughput"
	"DysonSphereBox/utils/exact"
)

// mapTapList 职责：为一组建筑索引重建对应关系。使用：只在非机器编号表中过滤已合并臂。边界：机器和其余实体的工序归属必须一对一保留。
func mapTapList(src, index []int, filter bool) ([]int, bool) {
	if src == nil {
		return nil, true
	}
	out := make([]int, 0, len(src))
	for _, k := range src {
		if k < 0 || k >= len(index) {
			return nil, false
		}
		if index[k] < 0 {
			if !filter {
				return nil, false
			}
			continue
		}
		out = append(out, index[k])
	}
	return out, true
}

// mapTapPort 职责：同步一个真实端口及其可选塔口。使用：重建摘要和比较两次验收。边界：不直接写入原塔口对象。
func mapTapPort(port *BoundaryPort, index []int) bool {
	n, ok := tapIndex(index, port.BuildingIndex)
	if !ok {
		return false
	}
	port.BuildingIndex = n
	if port.StationPort != nil {
		s := *port.StationPort
		s.StationIndex, ok = tapIndex(index, s.StationIndex)
		if !ok {
			return false
		}
		port.StationPort = &s
	}
	return true
}

// remapTapSummary 职责：更新装配阶段已有的带线、塔口、机器和边界编号。使用：在规则重建之前。边界：不跳过正式守恒及满负荷能力检查。
func remapTapSummary(l *LogisticsSummary, index []int) bool {
	if l == nil || len(l.PacketBelts) != 0 {
		return false
	}
	// 静态装配提示包含合并前的臂数，精修成品用新的逐档统计和实体验收结果替代。
	l.Checks = slices.DeleteFunc(l.Checks, func(v LogisticsCheck) bool {
		return v.RuleID == "dense-paired-filtered-outputs" || v.RuleID == "dense-short-paired-filtered-outputs"
	})
	for i := range l.Lanes {
		row := &l.Lanes[i]
		n, ok := mapTapList(row.BuildingIndices, index, true)
		if !ok {
			return false
		}
		row.BuildingIndices = n
	}
	for i := range l.ExternalPorts {
		if !mapTapPort(&l.ExternalPorts[i], index) {
			return false
		}
	}
	for i := range l.RateAnnotations {
		row := &l.RateAnnotations[i]
		n, ok := tapIndex(index, row.BuildingIndex)
		if !ok {
			return false
		}
		row.BuildingIndex = n
	}
	return true
}

// compactTapEntities 职责：只从已识别取料口和引用它的规范路线上撤下冗余爪。使用：私有实体图，所有合并组互斥。
// 边界：不能撤下机器臂或箱体臂，不能有其他实体直接连到撤下的臂。其余物流关系继续用原端点。
func compactTapEntities(e *finalizationEvidence, groups []tapReplacement, index []int) bool {
	net := e.denseMaterialNetworks
	if len(e.all) != len(index) {
		return false
	}
	dropped := map[*placed]bool{}
	for i, k := range index {
		if k >= 0 {
			continue
		}
		p := e.all[i]
		if p == nil || p.input == nil || p.output == nil || !surfaceIsBelt(p.input.record.ItemID) || !surfaceIsBelt(p.output.record.ItemID) || p.record.ItemID < 2011 || p.record.ItemID > 2013 {
			return false
		}
		dropped[p] = true
	}
	remove := func(a *placed) bool { return dropped[a] }
	for _, a := range e.all {
		if a == nil || remove(a.input) || remove(a.output) {
			return false
		}
	}
	found := 0
	for _, b := range transferBranches(e) {
		if !slices.ContainsFunc(b.arms, remove) {
			continue
		}
		if found >= len(groups) {
			return false
		}
		g := groups[found]
		if len(b.arms) != g.count {
			return false
		}
		for j, arm := range b.arms {
			if arm != e.all[g.arms[j]] || remove(arm) != (j > 0) {
				return false
			}
		}
		found++
	}
	if found != len(groups) {
		return false
	}
	update := func(routes []*transportRoute) {
		for _, r := range routes {
			if r == nil {
				continue
			}
			r.filters = slices.DeleteFunc(r.filters, remove)
		}
	}
	if net != nil {
		for _, g := range net.groups {
			if g == nil || !g.tapped {
				continue
			}
			for _, t := range g.taps {
				if t != nil {
					t.filters = slices.DeleteFunc(t.filters, remove)
				}
			}
		}
		update(net.physical)
		update(net.canonical)
	}
	if fly := e.denseFlyBlackbox; fly != nil {
		for _, f := range fly.facilities {
			f.entities = slices.DeleteFunc(f.entities, remove)
			update(f.routes)
		}
		for _, s := range fly.stores {
			s.entities = slices.DeleteFunc(s.entities, remove)
		}
	}
	for _, line := range e.machineLines {
		if line != nil && slices.ContainsFunc(line.all, remove) {
			return false
		}
	}
	update(e.transportRoutes)
	e.all = slices.DeleteFunc(e.all, remove)
	return remapTapSummary(e.logistics, index)
}

// compactTapDraft 职责：同步最终记录、重定位源、原型、绑定和区域计数。使用：先按母图序号应用局部升档，再对并联组做一次统一重排。
// 边界：只合并单区域的共享取料段。不在此阶段签发布局、功率或运行证明。
func compactTapDraft(d *geometryDraftData, e *finalizationEvidence, c *finalizationCloner, models map[int]int16) bool {
	p := &d.refinement
	index := tapRemap(len(d.records), p.taps)
	if index == nil || len(e.all) != len(d.records) {
		return false
	}
	combined := map[int]bool{}
	for _, g := range p.taps {
		for _, i := range g.arms[:g.count] {
			combined[i] = true
		}
		i := g.arms[0]
		r, a := &d.records[i], e.all[i]
		if a == nil || a.record.ItemID != r.ItemID || a.record.ModelIndex != r.ModelIndex || r.ModelIndex != models[int(r.ItemID)] ||
			(r.ItemID != g.from && a.transportBase != g.from) {
			return false
		}
		a.transportBase, a.transportModel, a.transferCount = g.from, models[int(g.to)], uint8(g.count)
		a.record.ItemID, a.record.ModelIndex = g.to, a.transportModel
		if !a.matchesTransport(int(g.from)) {
			return false
		}
		r.ItemID, r.ModelIndex = g.to, a.transportModel
	}
	p.plan.Changes = slices.DeleteFunc(slices.Clone(p.plan.Changes), func(x throughput.Change) bool { return combined[x.Index] })
	for j := range p.plan.Changes {
		k, ok := tapIndex(index, p.plan.Changes[j].Index)
		if !ok {
			return false
		}
		p.plan.Changes[j].Index = k
	}
	if d.surface != nil {
		s := copyFinalizationPointer(c, d.surface, c.buildSurfaceEncoding)
		if s.plan == nil || len(s.plan.Bands) != 1 || s.plan.Bands[0].BuildingCount != len(index) {
			return false
		}
		for i, j := range index {
			if j < 0 {
				delete(s.byBuilding, e.all[i])
			}
		}
		if m := s.relocation; m != nil && len(m.sourceRecords) > 0 {
			if len(m.sourceRecords) != len(index) {
				return false
			}
			for i, r := range d.records {
				m.sourceRecords[i].ItemID, m.sourceRecords[i].ModelIndex = r.ItemID, r.ModelIndex
			}
			var ok bool
			m.sourceRecords, ok = renumberTapRecords(m.sourceRecords, index)
			if !ok {
				return false
			}
		}
		d.surface = s
	}
	if !compactTapEntities(e, p.taps, index) {
		return false
	}
	var ok bool
	if d.records, ok = renumberTapRecords(d.records, index); !ok || len(d.records) != len(e.all) {
		return false
	}
	if d.surface != nil {
		d.surface.plan.Bands[0].BuildingCount = len(d.records)
	}
	d.bindings = slices.Clone(d.bindings)
	for i := range d.bindings {
		l := &d.bindings[i]
		if l.BuildingIndices, ok = mapTapList(l.BuildingIndices, index, true); !ok {
			return false
		}
		if l.MachineIndices, ok = mapTapList(l.MachineIndices, index, false); !ok {
			return false
		}
	}
	d.shared, ok = mapTapList(d.shared, index, true)
	return ok
}

// sameTapPorts 职责：核对新旧外口的物料、流量、方向、真实位置和槽位。使用：新图完成全部验收后。边界：顺序或编号映射不匹配时仍使用原图。
func sameTapPorts(before, after []BoundaryPort, index []int) bool {
	if index == nil || len(before) != len(after) {
		return false
	}
	for i, port := range before {
		v := after[i]
		if !mapTapPort(&port, index) || port.BuildingIndex != v.BuildingIndex || port.EdgeID != v.EdgeID || port.ItemID != v.ItemID || port.Kind != v.Kind || port.AreaIndex != v.AreaIndex || port.X != v.X || port.Y != v.Y || port.Z != v.Z || !exact.Equal(port.rate, v.rate) {
			return false
		}
		if (port.StationPort == nil) != (v.StationPort == nil) || port.StationPort != nil && *port.StationPort != *v.StationPort {
			return false
		}
	}
	return true
}
