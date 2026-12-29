package build

// 文件职责：从最终实体引用构造可手算的实物网络，防止按逻辑边重复计算物理成本。
// 使用：覆盖回环、汇流、跨区、端点、取消和联产支路。边界：只描述输送几何与评分，不表示游戏内流量实测。

import (
	"context"
	"errors"
	"math"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/utils/exact"
)

// conveyorTestRecords 职责：按给定格点组成连续编号带链。使用：测试中覆盖任意出边或建筑类型。边界：不生成编码文档。
func conveyorTestRecords(points ...vector) []blueprint.Building {
	out := make([]blueprint.Building, len(points))
	for i, p := range points {
		r := &out[i]
		r.Index, r.ItemID, r.InputObjIdx, r.OutputObjIdx = int32(i), 2001, -1, int32(i+1)
		r.LocalOffset.X, r.LocalOffset.Y, r.LocalOffset.Z = float32(p.x), float32(p.y), float32(p.z)
	}
	out[len(out)-1].OutputObjIdx = -1
	return out
}

// TestConveyorPhysicalAccess 职责：按真实取放宿主截止自由尾段。使用：双端和重复的逻辑端口。边界：既不穿过取放点，也不重复算共享边。
func TestConveyorPhysicalAccess(t *testing.T) {
	records := conveyorTestRecords(vector{}, vector{x: 1}, vector{x: 1, y: 1}, vector{y: 1}, vector{x: -1, y: 1}, vector{y: 1}, vector{})
	records[5].OutputObjIdx = -1
	records[6].ItemID, records[6].InputObjIdx = 2011, 3
	p := BoundaryPort{BuildingIndex: 0, Kind: "external-input"}
	q := BoundaryPort{BuildingIndex: 5, Kind: "target-output"}
	ports := []BoundaryPort{p, p, q, q, {BuildingIndex: 5, Kind: "external-input"}}
	var m LayoutMetrics
	if err := measureConveyorChains(context.Background(), records, ports, &m); err != nil {
		t.Fatal(err)
	}
	if !m.BeltGeometryMeasured || m.BeltTurns != 3 || m.BeltReversals != 1 || m.BeltReversalIndex != 4 || m.BeltAccessTurns != 3 || m.BeltAccessDetourGrid != 4 {
		t.Fatalf("实际带路或自由尾段统计不符 %+v", m)
	}
	var lower LayoutMetrics
	if err := measureConveyorChains(context.Background(), records, nil, &lower); err != nil {
		t.Fatal(err)
	}
	if lower.BeltTurns != m.BeltTurns || lower.conveyorEffort >= m.conveyorEffort || lower.BeltAccessTurns != 0 {
		t.Fatal("外口加项进入基础成本或丢失")
	}
	records[5].AreaIndex = 1
	if err := measureConveyorChains(context.Background(), records, ports, &m); err != nil {
		t.Fatal(err)
	}
	if m.BeltReversals != 0 || m.BeltReversalIndex != 0 || m.BeltAccessDetourGrid != 2 {
		t.Fatal("跨区仍在局部坐标系计算回头")
	}
}

// TestConveyorMergedAndCircularPaths 职责：验证合流前的两条支路与共用升降段只按实际几何记一次。使用：独立闭环检验首尾相接处。边界：无需逻辑物料线标签。
func TestConveyorMergedAndCircularPaths(t *testing.T) {
	records := conveyorTestRecords(vector{x: -1}, vector{y: -1}, vector{}, vector{x: 1, z: 1}, vector{x: 2, z: 1})
	records[0].OutputObjIdx = 2
	ports := []BoundaryPort{{BuildingIndex: 0, Kind: "external-input"}, {BuildingIndex: 1, Kind: "external-input"}}
	var m LayoutMetrics
	if err := measureConveyorChains(context.Background(), records, ports, &m); err != nil {
		t.Fatal(err)
	}
	if m.BeltTurns != 1 || m.BeltLifts != 1 || m.BeltReversals != 0 || m.BeltAccessTurns != 0 {
		t.Fatalf("共用带重复计量 %+v", m)
	}
	records = conveyorTestRecords(vector{}, vector{x: 1}, vector{x: 1, y: 1}, vector{y: 1})
	records[3].OutputObjIdx = 0
	if err := measureConveyorChains(context.Background(), records, nil, &m); err != nil {
		t.Fatal(err)
	}
	if m.BeltTurns != 4 || m.BeltTightTurns != 4 || m.BeltLifts != 0 {
		t.Fatalf("回环在数组首尾丢失角度 %+v", m)
	}
	records[0].Index = 9
	if err := measureConveyorChains(context.Background(), records, nil, &m); err == nil {
		t.Fatal("不连续编号被当作数组地址")
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if err := measureConveyorChains(ctx, records, nil, &m); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消未传递 %v", err)
	}
}

// TestConveyorContactWitnessAtZero 职责：检查首个定位索引可为零。使用：两条独立同高带。边界：重用度量对象时不得沿用旧索引。
func TestConveyorContactWitnessAtZero(t *testing.T) {
	records := conveyorTestRecords(vector{x: -1}, vector{x: 1}, vector{y: -1}, vector{y: 1})
	records[1].OutputObjIdx = -1
	m := LayoutMetrics{BeltCount: 4}
	if err := measureConveyorContacts(context.Background(), records, &m); err != nil {
		t.Fatal(err)
	}
	if m.BeltCrossings != 1 || m.BeltContactIndex != 0 || m.BeltContactPeer != 2 {
		t.Fatalf("交叉位置不符 %+v", m)
	}
	records[2].AreaIndex, records[3].AreaIndex = 1, 1
	if err := measureConveyorContacts(context.Background(), records, &m); err != nil {
		t.Fatal(err)
	}
	if m.BeltCrossings != 0 || m.BeltContactPeer != 0 {
		t.Fatal("跨区误报同层交叉")
	}
}

// TestConveyorCoProductShare 职责：检验在界面投影前按精确流量度量同一物料同一目标的多产物分流。使用：失衡、分散取放和不含余料三组。边界：逻辑端点不相同的份额不可合并。
func TestConveyorCoProductShare(t *testing.T) {
	lanes := []TransportLane{
		{SourceNodeID: "A", FlowKind: "leftover", ItemID: 3},
		{SourceNodeID: "A", FlowKind: "internal", EdgeID: "E", ItemID: 2, BuildingIndices: []int{1, 7}, rate: exact.Frac(231, 2)},
		{SourceNodeID: "A", FlowKind: "internal", EdgeID: "E", ItemID: 2, BuildingIndices: []int{5, 7}, rate: exact.Frac(9, 2)},
	}
	check := func(want float64) {
		t.Helper()
		got, err := coProductImbalance(context.Background(), lanes)
		if err != nil || math.Abs(got-want) > 1e-7 {
			t.Fatalf("期待 %g，得到 %g，错误 %v", want, got, err)
		}
	}
	check(.925)
	lanes[2].BuildingIndices[1] = 8
	check(0)
	lanes[2].BuildingIndices[1] = 7
	lanes[2].rate = exact.Frac(231, 2)
	check(0)
	lanes[2].rate = exact.Frac(9, 2)
	lanes[0].ItemID = 2
	check(0)
	lanes[0].SourceNodeID = "B"
	check(0)
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if _, err := coProductImbalance(ctx, lanes); !errors.Is(err, context.Canceled) {
		t.Fatal("取消未传递")
	}
}

// TestConveyorAxisWitness 职责：校验有向带上的斜接和回头定位。使用：覆盖零号、跨区、纯抬升、近轴和旧结果复用。边界：不把分拣臂计为皮带。
func TestConveyorAxisWitness(t *testing.T) {
	records := conveyorTestRecords(vector{}, vector{1, 1, 0}, vector{2, 1, 0}, vector{2, 2, 0}, vector{1, 2, 0}, vector{1, 2, 1}, vector{0, 2.001, 1}, vector{1, 3, 1})
	records[len(records)-1].AreaIndex = 1
	var m LayoutMetrics
	measure := func() {
		t.Helper()
		if err := measureConveyorChains(context.Background(), records, nil, &m); err != nil {
			t.Fatal(err)
		}
	}
	measure()
	if !m.BeltAxisMeasured || m.BeltDiagonalEdges != 1 || m.BeltDiagonalGrid != 1.4142 || m.BeltDiagonalIndex != 0 || m.BeltNarrowReturns != 1 || m.BeltReturnIndex != 3 {
		t.Fatalf("斜接和窄回头弯统计错误 %+v", m)
	}
	records = conveyorTestRecords(vector{}, vector{0, 1, 0}, vector{0, 1, .5}, vector{0, 2, 1})
	measure()
	if !m.BeltAxisMeasured || m.BeltDiagonalEdges != 0 || m.BeltDiagonalGrid != 0 || m.BeltNarrowReturns != 0 || m.BeltReturnIndex != 0 {
		t.Fatalf("复用结果残留 %+v", m)
	}
}

// TestConveyorMeasureDiagonalRun 职责：逐边检查长短斜线识别。使用：衔接、纯升降、逆转和多入汇流。边界：最长段可在编号零，旧结果不可残留。
func TestConveyorMeasureDiagonalRun(t *testing.T) {
	r := conveyorTestRecords(vector{}, vector{.5, .5, 0}, vector{.5, .5, 1}, vector{1.5, 1.5, 1}, vector{2.5, 2.5, 1}, vector{3.5, 3.5, 1}, vector{2.5, 2.5, 0}, vector{1.5, 1.5, 0})
	var m LayoutMetrics
	measure := func(edges, runs, origin int, peak float64) {
		t.Helper()
		if err := measureConveyorChains(context.Background(), r, nil, &m); err != nil {
			t.Fatal(err)
		}
		if m.BeltDiagonalEdges != edges || m.BeltDiagonalRuns != runs || m.BeltDiagonalIndex != origin || m.BeltDiagonalLongest != peak {
			t.Fatalf("斜带数%d 通道%d 从%d起最长%.4f", m.BeltDiagonalEdges, m.BeltDiagonalRuns, m.BeltDiagonalIndex, m.BeltDiagonalLongest)
		}
	}
	measure(6, 2, 2, 4.2426)
	r[0].OutputObjIdx = 3
	measure(6, 3, 3, 2.8284)
	r = r[:1]
	r[0].OutputObjIdx = -1
	measure(0, 0, 0, 0)
}

// TestConveyorMeasureDiagonalDirection 职责：单步微转不能累计为长直线。使用：偏角按初始方向计算。边界：临界两度内视作网格方向。
func TestConveyorMeasureDiagonalDirection(t *testing.T) {
	var m LayoutMetrics
	var run diagonalRun
	for i, deg := range []float64{1, 10, 14, 18, 22, 2} {
		a := deg * math.Pi / 180
		run.measure(vector{}, vector{math.Cos(a), math.Sin(a), 0}, i, &m)
	}
	if m.BeltDiagonalRuns != 2 || m.BeltDiagonalEdges != 4 || math.Abs(m.BeltDiagonalLongest-2) > 1e-6 {
		t.Fatal("连续斜线方向阈值不一致", m)
	}
}
