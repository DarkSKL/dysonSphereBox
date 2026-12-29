package build

// 文件职责：验证已批准的普通双面排保留真实供料和补电策略，既有候选不被覆盖。
// 使用：单独检验紧排规格派发。边界：机型适配和球面合法性由每个实际候选重新检验。

import "testing"

// TestStandardPairRefineScope 职责：保证只在确有原始单工序双面排胜出时继承紧排规格。
// 使用：覆盖未找到初解、普通单排和其它物流工况。边界：不改变原列表和胜出规格。
func TestStandardPairRefineScope(t *testing.T) {
	seed := ConnectedCandidateSpec{SpatialRows: true, GlobalPower: true, Limit: 180, ProductionPacking: ProductionPackingOptions{StandardPairedRows: true}}
	origin := seed
	input := &PreparedInput{request: Request{Mode: 1, Density: densityStandard, productions: make([]productionLine, 1)}}
	base := []ConnectedCandidateSpec{{Limit: 180}, seed}
	if got := standardPairRefinements(input, &seed, base); len(got) != 1 || !got[0].ProductionPacking.RefineStandardColumns || !got[0].ProductionPacking.CompactPorts || !got[0].ProductionPacking.StandardPairedRows || got[0].ProductionPacking.ClusterRows || !got[0].SpatialRows || !got[0].GlobalPower {
		t.Fatal("紧排未沿用真实机排")
	}
	if seed.ProductionPacking != origin.ProductionPacking || base[1].ProductionPacking != origin.ProductionPacking {
		t.Fatal("修改原候选")
	}
	for _, winner := range []*ConnectedCandidateSpec{nil, &base[0], {SpatialRows: true, GlobalPower: true, Limit: 190, ProductionPacking: seed.ProductionPacking}} {
		if len(standardPairRefinements(input, winner, base)) != 0 {
			t.Fatal("未批准原规格")
		}
	}
	if len(standardPairRefinements(input, &seed, base[:1])) != 0 {
		t.Fatal("未保留原列表")
	}
	input.request.Mode = 2
	if len(standardPairRefinements(input, &seed, base)) != 0 {
		t.Fatal("配送模式误入")
	}
	input.request.Mode = 1
	input.request.Density = densityDense
	if len(standardPairRefinements(input, &seed, base)) != 0 {
		t.Fatal("密铺误入")
	}
	input.request.Density = densityStandard
	input.request.productions = make([]productionLine, 2)
	if len(standardPairRefinements(input, &seed, base)) != 0 {
		t.Fatal("多工序误入")
	}
}
