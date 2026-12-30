package build

// 文件职责：使原生箱面供料的多路整机拆分同时满足取料端与下游等宽消费排。
// 使用：已按独立工序整分、某条原料带仍需多个箱面合流时。边界：只保留不增加箱面总量的原料整分，仍需按原规范边重新分配和验收。

import "DysonSphereBox/utils/exact"

// matchDistributorFaces 职责：将一端必须由两组箱臂合流、另一端又供给两条等宽消费排的满载机器行改为独立供料。
// 使用：只有同一原料从单一外口边进入本工序且所有新行各用一组臂时才改排。边界：不借用中间物料或喷涂回流，不扩大行宽。
// 逻辑流：核对原料规范边 => 按真实箱面能力累积所需取料方向数 => 仅在原端口数内尝试整行配对。
func (b *builder) matchDistributorFaces(prior consumerSupplyPlan, base, rows []*transportRow, parts []transportRowAllocation) consumerSupplyPlan {
	if b.denseFlyBlackbox == nil || b.flowGraph == nil || !exact.IsPositive(b.directBoundaryLaneLimit) || len(prior.widths) < 2 || prior.pairedDemand || len(base) == 0 || len(parts) == 0 {
		return prior
	}
	p := base[0]
	if len(p.recipe.Items) != 1 || p.info.MachineCount < 2 || p.info.facts == nil {
		return prior
	}
	item := p.recipe.Items[0]
	rate := p.info.netInputs[item]
	if !exact.IsPositive(rate) || !exact.Equal(rate, p.info.facts.ConfiguredGrossInputs[item]) {
		return prior
	}
	node := b.flowGraph.Edges[parts[0].edge].SourceNodeID
	raw := false
	for _, edge := range b.flowGraph.Edges {
		if edge.ItemID != item || edge.TargetNodeID != node {
			continue
		}
		if raw || edge.FlowKind != "external-input" || !exact.Equal(edgeAmount(edge), rate) {
			return prior
		}
		raw = true
	}
	if !raw {
		return prior
	}
	use := exact.MustQuo(rate, exact.Mul(exact.Int(int64(p.info.MachineCount)), b.directBoundaryLaneLimit))
	faces := 0
	for _, n := range prior.widths {
		faces += rateCeilCount(exact.Mul(use, exact.Int(int64(n))))
	}
	if faces <= len(prior.widths) {
		return prior
	}
	trial := consumerSupplyChoice(base, rows, parts, b.flowGraph, true)
	if !trial.pairedDemand || len(trial.widths) > faces {
		return prior
	}
	for _, n := range trial.widths {
		if exact.Cmp(exact.Mul(use, exact.Int(int64(n))), exact.Int(1)) > 0 {
			return prior
		}
	}
	return trial
}
