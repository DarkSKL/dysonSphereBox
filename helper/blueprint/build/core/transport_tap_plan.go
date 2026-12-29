package build

// 文件职责：在同一物料主干到同一支路的连续取料口上，用一台同跨度高档爪接替多台低档爪。
// 使用：只核对已验收的原料取料路线和共享物料模块。边界：机器臂、仓臂、其他分支、供需配额和全部传送带不可改接。

import (
	"context"
	"slices"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/internal/throughput"
	"DysonSphereBox/utils/exact"
)

// tapReplacement 职责：记录一个共享取料支路的等效替换。使用：保留首个抓取点，删除其余并联爪。边界：整组最多四台，所有索引均指向原图。
type tapReplacement struct {
	arms     [4]int
	count    int
	from, to int16
}

// compatibleTap 职责：核对同一支路原爪方向、跨度、档位与连接。使用：仅限共享主干与消费者带都按相同顺序连续前进。
// 边界：另一条已选升档必须算入替换前的总能力。单台三级仍不够时保留整组，不使用集装科技。
func compatibleTap(doc []blueprint.Building, indices map[*placed]int, arms []*placed, item int, changed map[int]int16) (tapReplacement, bool) {
	if len(arms) < 2 || len(arms) > 4 {
		return tapReplacement{}, false
	}
	t := tapReplacement{count: len(arms)}
	need := exact.Zero()
	for k, arm := range arms {
		i, ok := indices[arm]
		if !ok || arm == nil || arm.owner != arms[0].owner || arm.transportBase != 0 || arm.productionRate != nil {
			return tapReplacement{}, false
		}
		r := &doc[i]
		if k == 0 {
			t.from = r.ItemID
		}
		if r.ItemID != t.from || r.ItemID != arm.record.ItemID || (r.ItemID != 2011 && r.ItemID != 2012) || len(r.Parameters) != 1 || r.Parameters[0] != 1 ||
			int(r.FilterID) != item || r.InputFromSlot != -1 || r.OutputToSlot != -1 || r.InputObjIdx < 0 || r.OutputObjIdx < 0 || int(r.InputObjIdx) >= len(doc) || int(r.OutputObjIdx) >= len(doc) ||
			!surfaceIsBelt(doc[r.InputObjIdx].ItemID) || !surfaceIsBelt(doc[r.OutputObjIdx].ItemID) {
			return tapReplacement{}, false
		}
		if k > 0 {
			prev := &doc[t.arms[k-1]]
			if prev.AreaIndex != r.AreaIndex || doc[prev.InputObjIdx].OutputObjIdx != r.InputObjIdx || doc[prev.OutputObjIdx].OutputObjIdx != r.OutputObjIdx {
				return tapReplacement{}, false
			}
		}
		actual := t.from
		if level, ok := changed[i]; ok {
			actual = level
		}
		need = exact.Add(need, inserterCapacityPerMinute(int(actual-2010), 1))
		t.arms[k] = i
	}
	for grade := t.from + 1; grade <= 2013; grade++ {
		if exact.Cmp(inserterCapacityPerMinute(int(grade-2010), 1), need) >= 0 {
			t.to = grade
			return t, true
		}
	}
	return tapReplacement{}, false
}

// tapRemap 职责：把原建筑序号映射到去重后的连续序号。使用：记录、绑定、统计和端口共用。边界：同一实体不能参与两组变更。
func tapRemap(n int, groups []tapReplacement) []int {
	index := make([]int, n)
	for _, g := range groups {
		if g.count < 2 || g.count > len(g.arms) {
			return nil
		}
		for j, k := range g.arms[:g.count] {
			if k < 0 || k >= n || index[k] != 0 {
				return nil
			}
			index[k] = 1
			if j > 0 {
				index[k] = -1
			}
		}
	}
	next := 0
	for i, j := range index {
		if j >= 0 {
			index[i] = next
			next++
		}
	}
	return index
}

// tapIndex 职责：核对保留项的编号映射。使用：只允许非负数组序号。边界：越界、引用已删除爪均不能继续。
func tapIndex(index []int, i int) (int, bool) {
	if i < 0 || i >= len(index) || index[i] < 0 {
		return 0, false
	}
	return index[i], true
}

// renumberTapRecords 职责：在独占数组中移除并联冗余臂并修正指向。使用：真实文档和重定位源记录必须同步。边界：不得丢弃被任何保留实体引用的节点。
func renumberTapRecords(records []blueprint.Building, index []int) ([]blueprint.Building, bool) {
	if len(records) != len(index) {
		return nil, false
	}
	n := 0
	for i, k := range index {
		if k < 0 {
			continue
		}
		r := records[i]
		if int(r.Index) != i || k != n {
			return nil, false
		}
		r.Index = int32(k)
		for _, ref := range []*int32{&r.InputObjIdx, &r.OutputObjIdx} {
			if *ref < 0 {
				continue
			}
			next, ok := tapIndex(index, int(*ref))
			if !ok {
				return nil, false
			}
			*ref = int32(next)
		}
		records[k] = r
		n++
	}
	clear(records[n:])
	return records[:n:n], true
}

// transferBranch 职责：指明一组运料方向已验收的过滤爪。使用：按原料模块和线路登记顺序提取。边界：供给仓只处理带到带转接，不改动箱体臂。
type transferBranch struct {
	arms     []*placed
	item     int
	external bool
}

// transferBranches 职责：提取按同一主带顺序注册的消费取料组。使用：装配快照及其独占副本。边界：成品、剩余出口和返料不参与合并。
func transferBranches(e *finalizationEvidence) []transferBranch {
	var branches []transferBranch
	add := func(arms []*placed, item int, external bool) {
		if len(arms) >= 2 && len(arms) <= 4 {
			branches = append(branches, transferBranch{arms, item, external})
		}
	}
	routes := e.transportRoutes
	if net := e.denseMaterialNetworks; net != nil {
		if !net.committed {
			return nil
		}
		for _, g := range net.groups {
			if g == nil || !g.tapped {
				continue
			}
			for _, tap := range g.taps {
				if tap != nil {
					add(tap.filters, g.item, false)
				}
			}
		}
		// 一组聚合供给可能对应多条规范边。只遍历去重后的物理干线，避免合并一次又重复计数。
		routes = net.physical
	}
	for _, r := range routes {
		if r == nil || r.to == nil || r.inputRole != recipeInputRole || r.localCofeed || r.foundryTap || r.priorityInput != nil {
			continue
		}
		if r.from == nil && r.edge.FlowKind == "external-input" {
			add(r.filters, r.edge.ItemID, true)
		} else if r.from != nil && r.edge.FlowKind == "internal" {
			add(r.filters, r.edge.ItemID, false)
		}
	}
	return branches
}

// planTapReplacements 职责：对取料合并后的真实设备和端口再次证明固定负荷成立。使用：与同图换档一起计算，组合失败仍可单独换档。
// 边界：不靠旧并联总额替代新图验证。局部预算超时、未覆盖设备、跨区和已启用监测器的图不合并。
func planTapReplacements(ctx context.Context, d *finalizedGeometry, plan throughput.Estimate, lines []throughput.Line, ports []throughput.Port, percent int) []tapReplacement {
	if len(d.document.Areas) != 1 || d.request.Setting.EnableFlowMonitor || d.request.Setting.UseMixed || ctx.Err() != nil {
		return nil
	}
	branches := transferBranches(d.evidence)
	if len(branches) == 0 {
		return nil
	}
	ids := make(map[*placed]int, len(d.evidence.all))
	for i, b := range d.evidence.all {
		ids[b] = i
	}
	changed := map[int]int16{}
	for _, e := range plan.Changes {
		changed[e.Index] = e.To
	}
	var groups []tapReplacement
	for _, b := range branches {
		if t, ok := compatibleTap(d.document.Buildings, ids, b.arms, b.item, changed); ok {
			// 内供双爪不能跨两级。三爪替换的新增额定能力，须与相邻支路一起复核。
			if !b.external && t.count == 2 && t.to != t.from+1 {
				continue
			}
			groups = append(groups, t)
		}
	}
	if len(groups) == 0 || ctx.Err() != nil {
		return nil
	}
	index := tapRemap(len(d.document.Buildings), groups)
	if index == nil {
		return nil
	}
	facts, err := loadAssemblyFacts()
	if err != nil {
		return nil
	}
	records := slices.Clone(d.document.Buildings)
	for i, to := range changed {
		records[i].ItemID, records[i].ModelIndex = to, facts.models[int(to)]
	}
	for _, group := range groups {
		r := &records[group.arms[0]]
		r.ItemID, r.ModelIndex = group.to, facts.models[int(group.to)]
	}
	records, ok := renumberTapRecords(records, index)
	if !ok {
		return nil
	}
	// 两组参数都是本次提案的临时切片，机器索引来自冻结绑定，必须先复制。
	// 落选时还要用原编号试算省料，不能在这份临时提案中重排调用方的端点。
	lines = slices.Clone(lines)
	ports = slices.Clone(ports)
	for k, line := range lines {
		lines[k].Machines = slices.Clone(line.Machines)
		for j, i := range line.Machines {
			n, ok := tapIndex(index, i)
			if !ok {
				return nil
			}
			lines[k].Machines[j] = n
		}
	}
	for k, p := range ports {
		n, ok := tapIndex(index, p.Index)
		if !ok {
			return nil
		}
		ports[k].Index = n
	}
	prior := make([]throughput.Transfer, 0, len(groups))
	kept := make(map[int]bool, len(groups))
	for _, g := range groups {
		n := index[g.arms[0]]
		prior = append(prior, throughput.Transfer{Index: n, From: g.from, Count: g.count})
		kept[n] = true
	}
	for _, e := range plan.Changes {
		n := index[e.Index]
		if n < 0 || kept[n] || e.From < 2011 {
			continue
		}
		r := records[n]
		if r.InputObjIdx >= 0 && r.OutputObjIdx >= 0 && surfaceIsBelt(records[r.InputObjIdx].ItemID) && surfaceIsBelt(records[r.OutputObjIdx].ItemID) {
			prior = append(prior, throughput.Transfer{Index: n, From: e.From, Count: 1})
		}
	}
	if !throughput.Fits(ctx, records, d.request.Plan, lines, ports, percent, prior) || ctx.Err() != nil {
		return nil
	}
	return groups
}
