package build

// 文件职责：识别两路等额直递的 1:2:1 局部组。只看规范份额、配置毛流、槽与臂能力。

import (
	"math"
	"slices"

	"DysonSphereBox/helper/quant"
)

type mallRatioCell struct {
	ids  [4]int
	arms map[*transportRoute]float64
}

// mallRatioCandidates 先从规范图筛相容的三级工序，避免为无关小厂增加几何候选。
func mallRatioCandidates(input *PreparedInput) []ConnectedCandidateSpec {
	if input.request.Mode != 1 || input.request.Plan.MachineCount <= 24 {
		return nil
	}
	owners := map[string]int{}
	for _, node := range input.graph.Nodes {
		if node.Kind == "production" {
			owners[node.ID] = node.ProductionIndex
		}
	}
	incoming := map[string][]quant.FlowEdge{}
	outgoing := map[string][]quant.FlowEdge{}
	for _, edge := range input.graph.Edges {
		_, source := owners[edge.SourceNodeID]
		_, sink := owners[edge.TargetNodeID]
		if edge.FlowKind == "internal" && source && sink {
			incoming[edge.TargetNodeID] = append(incoming[edge.TargetNodeID], edge)
			outgoing[edge.SourceNodeID] = append(outgoing[edge.SourceNodeID], edge)
		}
	}
	productions := input.request.Plan.Productions
	for node, owner := range owners {
		if productions[owner].MachineCount < 2 {
			continue
		}
		for _, a := range incoming[node] {
			for _, z := range outgoing[node] {
				if a.SourceNodeID != z.TargetNodeID {
					first, middle, last := productions[owners[a.SourceNodeID]], productions[owner], productions[owners[z.TargetNodeID]]
					if _, _, ok := mallRatioFullArms(first, middle, last, a.ItemID, z.ItemID); !ok {
						continue
					}
					return []ConnectedCandidateSpec{
						{MallCells: MallCellSpec{MachinesPerCell: 4, Profile: 1, SharedFurnaceRows: true, RatioCells: true}},
						{MallCells: MallCellSpec{MachinesPerCell: 4, Profile: 0, SharedFurnaceRows: true, RatioCells: true}},
					}
				}
			}
		}
	}
	return nil
}

func mallRatioFullArms(first, middle, last quant.Production, in, out int) (float64, float64, bool) {
	for _, p := range []quant.Production{first, middle, last} {
		if p.MachineCount <= 0 || p.Capacity == nil || p.Capacity.Basis != quant.ProductionCapacityBasisConfiguredFullLoad {
			return 0, 0, false
		}
	}
	from := productionItemRate(first.Capacity.GrossOutputs, in) / float64(first.MachineCount)
	take := productionItemRate(middle.Capacity.GrossInputs, in) / float64(middle.MachineCount)
	give := productionItemRate(middle.Capacity.GrossOutputs, out) / float64(middle.MachineCount)
	to := productionItemRate(last.Capacity.GrossInputs, out) / float64(last.MachineCount)
	return take, give, in != out && finitePositive(take) && finitePositive(give) &&
		math.Abs(from-2*take) <= 1e-6 && math.Abs(to-2*give) <= 1e-6
}

// mallRatioCells 要求每台中间机的独占直递来料和独占去向。首尾允许两个实际臂，
// 各机器的整机毛流须与该拓扑的整数配比吻合。
func (b *builder) mallRatioCells(input *PreparedInput, plan periodicPlan) []mallRatioCell {
	out := make([][]machineDirectWire, len(plan.facts.rows))
	in := make(map[[2]int]int)
	for _, wire := range plan.wires {
		out[wire.from] = append(out[wire.from], wire)
		in[[2]int{wire.to, wire.route.edge.ItemID}]++
	}
	equal := func(a, c float64) bool { return finitePositive(a) && math.Abs(a-c) <= 1e-6 }
	var cells []mallRatioCell
	used := map[int]bool{}
	for i, arms := range out {
		if used[i] || len(arms) != 2 || len(plan.facts.rows[i].outputs) != 2 {
			continue
		}
		a, c := arms[0], arms[1]
		if a.to == c.to || used[a.to] || used[c.to] || len(out[a.to]) != 1 || len(out[c.to]) != 1 ||
			len(plan.facts.rows[a.to].outputs) != 1 || len(plan.facts.rows[c.to].outputs) != 1 {
			continue
		}
		d, e := out[a.to][0], out[c.to][0]
		if d.to != e.to || used[d.to] || d.to == i || d.to == a.to || d.to == c.to {
			continue
		}
		rows := plan.facts.rows
		if rows[a.to].owner != rows[c.to].owner || rows[i].owner == rows[a.to].owner ||
			rows[d.to].owner == rows[i].owner || rows[d.to].owner == rows[a.to].owner {
			continue
		}
		first, last := a.route.edge.ItemID, d.route.edge.ItemID
		if first == last || c.route.edge.ItemID != first || e.route.edge.ItemID != last ||
			in[[2]int{a.to, first}] != 1 || in[[2]int{c.to, first}] != 1 || in[[2]int{d.to, last}] != 2 ||
			!equal(a.route.rate, c.route.rate) || !equal(d.route.rate, e.route.rate) {
			continue
		}
		p, q, r := input.request.Plan.Productions[rows[i].owner], input.request.Plan.Productions[rows[a.to].owner], input.request.Plan.Productions[rows[d.to].owner]
		midIn, midOut, ok := mallRatioFullArms(p, q, r, first, last)
		if !ok || a.route.rate > midIn+1e-6 || d.route.rate > midOut+1e-6 ||
			math.Max(midIn, midOut) > inserterCapacityPerMinute(b.setting.InserterLv, 1)+1e-6 {
			continue
		}
		ids := [4]int{i, a.to, c.to, d.to}
		for _, id := range ids {
			used[id] = true
		}
		cells = append(cells, mallRatioCell{ids: ids, arms: map[*transportRoute]float64{
			a.route: midIn, c.route: midIn, d.route: midOut, e.route: midOut,
		}})
	}
	return cells
}

// mallRatioPartition 把确认的局部工序留作刚体，再让剩下的机器沿既有规则匹配。
func mallRatioPartition(plan periodicPlan, limit int, installed []bool, cells []mallRatioCell) [][]int {
	var groups [][]int
	restricted := slices.Clone(installed)
	for _, cell := range cells {
		groups = append(groups, slices.Clone(cell.ids[:]))
		for _, id := range cell.ids {
			restricted[id] = true
		}
	}
	rest := plan
	rest.wires = slices.DeleteFunc(slices.Clone(plan.wires), func(w machineDirectWire) bool { return restricted[w.from] || restricted[w.to] })
	return append(groups, slices.DeleteFunc(mallPartition(rest, limit), func(g []int) bool { return restricted[g[0]] })...)
}

// mallRatioLayoutFits 只认可全部四根直递臂确实存在、槽位互异且达到配置毛流的局部几何。
func (b *builder) mallRatioLayoutFits(layout machineDirectLayout, plan periodicPlan, originals []*transportRoute, cell mallRatioCell) bool {
	if len(cell.arms) == 0 {
		return true
	}
	if len(layout.links) != len(plan.wires) {
		return false
	}
	required := 0
	for i, wire := range plan.wires {
		j := slices.Index(plan.routes, wire.route)
		if j < 0 {
			return false
		}
		if full := cell.arms[originals[j]]; full > 0 {
			reach := layout.links[i].reach
			if reach == 0 || inserterCapacityPerMinute(b.setting.InserterLv, reach)+1e-6 < full {
				return false
			}
			required++
		}
	}
	return required == len(cell.arms)
}
