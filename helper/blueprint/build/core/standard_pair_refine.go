package build

// 文件职责：以已经过全厂验收的首轮双面机排为起点，保留同一接线方式做紧排。
// 使用：普通直连的独立进出料工厂。边界：没有明确获选的首轮规格时交给原先的候选枚举。

// standardPairRefinements 职责：按被选中的分栏缩短厂界接头。机排之间需保留原坡道铺设空间。
// 使用：原装配需要有相同的行距约束、补电策略和原料分组。边界：不改变初选和原单排列举，不引入新候选预算。
func standardPairRefinements(input *PreparedInput, winner *ConnectedCandidateSpec, base []ConnectedCandidateSpec) []ConnectedCandidateSpec {
	if winner == nil || input.Mode() != 1 || input.Density() != densityStandard || len(input.request.productions) != 1 || !winner.GlobalPower || !winner.SpatialRows ||
		winner.ProductionPacking != (ProductionPackingOptions{StandardPairedRows: true}) {
		return nil
	}
	for _, seed := range base {
		if seed.ProductionPacking != winner.ProductionPacking || !seed.GlobalPower || !seed.SpatialRows || seed.Limit != winner.Limit ||
			seed.LegacyInputs != winner.LegacyInputs || seed.CascadeModel != winner.CascadeModel || seed.DenseSpan != winner.DenseSpan {
			continue
		}
		compact := seed
		compact.ProductionPacking.CompactPorts = true
		compact.ProductionPacking.RefineStandardColumns = true
		return []ConnectedCandidateSpec{compact}
	}
	return nil
}
