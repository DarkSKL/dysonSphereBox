package build

// 文件职责：核对工序塔整排容量、回收出口和多塔累计份额。
// 使用：小型规范图回归。边界：不替代原图解码、球面或物流机队运行验证。

import (
	"context"
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// TestRecoveryStationScope 职责：保证普通、密铺两档与两种坡度共用资格。使用：对比阈值与锁定分支。边界：只有实际的联产余料大组可以进入本候选。
func TestRecoveryStationScope(t *testing.T) {
	source := func() *PreparedInput {
		i := directCapacityInput(256)
		i.request.Mode = 3
		i.request.Plan.MachineCount = 500
		i.request.Plan.Leftovers = []quant.ItemRate{{ItemID: 2}}
		i.request.productions[0].Outputs = []quant.ItemRate{{ItemID: 1}, {ItemID: 2}}
		i.request.productions = append(i.request.productions, productionLine{Production: quant.Production{MachineCount: 244}, facts: &quant.ProductionFacts{}})
		i.request.SurfaceLayout = &SurfaceLayout{Mode: "autoTropic", GridSegment: defaultSurfaceGridSegment}
		i.graph = &quant.FlowGraph{Nodes: []quant.FlowNode{{Kind: "production", ID: "a", ProductionIndex: 0}}, Edges: []quant.FlowEdge{{SourceNodeID: "a", FlowKind: "leftover", ItemID: 2}}}
		return i
	}
	for _, density := range []string{densityStandard, densityDense} {
		for _, limit := range []bool{false, true} {
			i := source()
			i.request.Density, i.request.Setting.DisableVerticalBelts = density, limit
			if !productionRecoveryEligible(i) {
				t.Fatalf("未接受 %s 限坡 %v", density, limit)
			}
		}
	}
	for name, change := range map[string]func(*PreparedInput){
		"小厂":  func(i *PreparedInput) { i.request.productions[0].MachineCount-- },
		"非主体": func(i *PreparedInput) { i.request.Plan.MachineCount = 513 },
		"独立带": func(i *PreparedInput) { i.policy.separateBelts = true },
		"混带":  func(i *PreparedInput) { i.request.Setting.UseMixed = true },
		"直连":  func(i *PreparedInput) { i.request.Mode = 1 },
		"监测":  func(i *PreparedInput) { i.request.Setting.EnableFlowMonitor = true },
		"缓存":  func(i *PreparedInput) { i.request.Setting.EnableIntermediateBuffer = true },
		"曲速":  func(i *PreparedInput) { i.request.Setting.RequestStationWarpers = true },
		"集装":  func(i *PreparedInput) { i.request.Setting.StationInputPilerLevel = 2 },
		"喷涂":  func(i *PreparedInput) { i.request.productions[1].IncreasePoints = 1 },
		"缺回收": func(i *PreparedInput) { i.graph.Edges[0].FlowKind = "internal" },
		"错工序": func(i *PreparedInput) { i.graph.Nodes[0].ProductionIndex = 1 },
	} {
		i := source()
		change(i)
		if productionRecoveryEligible(i) {
			t.Errorf("%s 错误启用", name)
		}
	}
}

// TestRecoveryStationRows 职责：区分进出料高峰与回收口数量。使用：用有理数在带速边界两侧试排。边界：不合并旧行或改变输入。
func TestRecoveryStationRows(t *testing.T) {
	_, p, _ := reserveFixture(60)
	counts := []int{30, 30}
	for _, v := range []struct {
		in, out materialRate
		want    []int
	}{
		{exact.Int(3420), exact.Int(300), []int{30, 30}},
		{exact.Frac(3420000001, 1000000), exact.Int(300), []int{15, 15, 15, 15}},
		{exact.Int(300), exact.Int(3600), []int{15, 15, 15, 15}},
	} {
		p.facts.ConfiguredGrossInputs = map[int]materialRate{1: v.in}
		p.facts.ConfiguredGrossOutputs = map[int]materialRate{2: v.out, 3: exact.Int(60)}
		got, err := recoveryStationRows(p, counts, exact.Int(1800))
		if err != nil || !slices.Equal(got, v.want) || !slices.Equal(counts, []int{30, 30}) {
			t.Fatalf("额定 %v/%v 得到 %v，期望 %v，错误 %v", v.in, v.out, got, v.want, err)
		}
	}
	row := &denseStationRow{routes: []int{2, 3, 4}}
	ports := recoveryStationPorts(row, []denseStationRoute{{leftover: true}, {}, {}, {leftover: true}, {}})
	if ports != 4 {
		t.Fatalf("应保留独立回收口，得到 %d 个物理端口", ports)
	}
}

// TestRecoveryStationShares 职责：两座相同塔的入塔带要按全厂位置求实际余料。使用：前组已覆盖四份，第二组跨过余料终点。边界：尾塔不重复提取余料，旋转只更新所属偏移。
func TestRecoveryStationShares(t *testing.T) {
	tower1, tower2 := &placed{}, &placed{}
	tower1.record.ItemID, tower2.record.ItemID = 2103, 2103
	graph := &quant.FlowGraph{Nodes: []quant.FlowNode{{ID: "p", Kind: "production", ProductionIndex: 0}}, Edges: []quant.FlowEdge{
		{ID: "a", SourceNodeID: "p", FlowKind: "leftover", ItemID: 2, RatePerMinute: 6},
		{ID: "b", SourceNodeID: "p", FlowKind: "internal", ItemID: 2, RatePerMinute: 6},
	}}
	b := &builder{flowGraph: graph}
	for range 3 {
		b.stationLinks = append(b.stationLinks, stationTransportLink{owner: 0, output: true, item: 2, rate: exact.Int(4)})
	}
	uses, err := b.planStationLeftovers(context.Background(), 1)
	if err != nil || len(uses) != 1 || uses[0].linkIndex != 1 || !exact.Equal(uses[0].rate, exact.Int(2)) {
		t.Fatalf("后续塔重复导出份额 %v %v", uses, err)
	}
	b.stationLeftovers = []stationLeftoverReturn{{tower: tower1, offset: vector{3, 2, 0}}, {tower: tower2, offset: vector{1, -3, 0}}}
	b.rotateRecoveryOffsets(denseSpatialUnit{entities: []*placed{tower1}})
	if b.stationLeftovers[0].offset != (vector{2, -3, 0}) || b.stationLeftovers[1].offset != (vector{1, -3, 0}) {
		t.Fatal("回收口相对方向跨块变更")
	}
}
