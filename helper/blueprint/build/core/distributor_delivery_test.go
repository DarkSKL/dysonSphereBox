package build

// 文件职责：验证局部供给结束后交付箱的试装条件与几何。
// 使用：从真实带宽门槛检查派生组与失败回退。边界：整图可达性与运输余量仍由真实成品验收。

import (
	"context"
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"DysonSphereBox/helper/quant"
)

// TestDistributorDeliveryDockFallback 职责：校验新增交付组的单一触发与无损回退。
// 使用：比较原有局部供给、全场和备用组的完整顺序。边界：目标容量恰够时不多试一轮，失败时不屏蔽旧规格。
func TestDistributorDeliveryDockFallback(t *testing.T) {
	input := supplyWindowInput()
	input.request.Plan.MachineCount = 1024
	input.nativeWorkload = 1024
	input.request.Plan.RawInputs[0].RatePerMinute = 61440
	input.graph = &quant.FlowGraph{Edges: []quant.FlowEdge{
		{ID: "ore", ItemID: 1001, FlowKind: "external-input", RatePerMinute: 61440},
		{ID: "ingot", ItemID: 1101, FlowKind: "target-output", RatePerMinute: 31 * 1800},
	}}
	original := []DistributorCandidateSpec{{GroupID: "dense-blackbox", Topology: DistributorDenseBlackbox, Scale: .85, Order: 2}}
	specs := func() []DistributorCandidateSpec {
		return prioritizeLargeDistributor(input, append([]DistributorCandidateSpec(nil), original...))
	}
	before := specs()
	if len(before) != 3 || before[0].GroupID != distributorSupplyGroup {
		t.Fatal("未达首窗压力就增加交付试装")
	}
	input.graph.Edges[1].RatePerMinute++
	after := specs()
	if len(after) != len(before)+1 || after[0].GroupID != distributorDeliveryGroup || len(after[0].Fallback.AfterGroups) != 0 || !after[0].ProductionPacking.LocalSupplyCells {
		t.Fatal("应当只新增一个独立的交付组")
	}
	before[0].Fallback = DistributorFallback{AfterGroups: []string{distributorDeliveryGroup}, RequireFailure: true, RequireNoSuccess: true}
	if !reflect.DeepEqual(before, after[1:]) {
		t.Fatal("交付组失败后没有恢复已配置的完整候选链")
	}
	got, err := normalizeDistributorCandidateSpecs(context.Background(), input, after)
	if err != nil || !reflect.DeepEqual(got, after) {
		t.Fatalf("规范化漏掉回退组 %v", err)
	}
	input.graph.Edges[1].FlowKind = "leftover"
	if input.preferDeliveryDocks() {
		t.Fatal("副产物数量不能触发目标交付试装")
	}
	input.graph.Edges[1].FlowKind = "target-output"
	input.request.SurfaceLayout.ExpandAdjacent = false
	for _, spec := range specs() {
		if spec.GroupID == distributorDeliveryGroup {
			t.Fatal("未经许可跨纬带试装")
		}
	}
}

// TestDistributorDeliveryPhase 职责：两端各留一格切向后，横移仍应沿同一轴。
// 使用：复现出口相差四格时连续四段斜插的旧几何。边界：不靠缩短切线或删除中间节点消除偏移。
func TestDistributorDeliveryPhase(t *testing.T) {
	for turn := 0; turn < 4; turn++ {
		direction := denseRotateVector(vector{x: 1}, turn)
		target := denseRotateVector(vector{x: 2, y: -4}, turn)
		path := sampleFlyCellFeed(vector{}, target, direction, direction)
		if len(path) < 5 || path[0] != (vector{}) || path[1] != direction || path[len(path)-1] != target {
			t.Fatal("切线或末端丢失")
		}
		for i := 1; i < len(path); i++ {
			prev, p := path[i-1], path[i]
			if math.Abs((p.x-prev.x)*(p.y-prev.y)) > 1e-9 || p == prev {
				t.Fatalf("意外斜接或退化 %v", path)
			}
		}
	}
}

// TestDistributorDeliveryProtectedPort 职责：核对合流保护及取消、过期错误身份。
// 使用：构造有两个真实来源的箱口。边界：局部试装不得改写路线、占位或成员关系。
func TestDistributorDeliveryProtectedPort(t *testing.T) {
	source, end := &placed{}, &placed{}
	r := &transportRoute{start: source, end: end, from: &transportRow{}, edge: quant.FlowEdge{FlowKind: "target-output"}}
	f := &denseFlyBoundaryFacility{endpoint: &flyTransportEndpoint{}, routes: []*transportRoute{r}}
	b := &builder{denseFlyBlackbox: &denseFlyBlackboxState{facilities: []*denseFlyBoundaryFacility{f}}}
	units := []denseSpatialUnit{{row: r.from, entities: []*placed{source}}, {entities: []*placed{end}}}
	members := map[*placed]int{source: 0, end: 1}
	removed := make([]bool, 2)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	expired, stop := context.WithDeadline(context.Background(), time.Unix(1, 0))
	defer stop()
	for _, ctx := range []context.Context{context.Background(), cancelled, expired} {
		err := b.dockFlyDeliveries(ctx, units, removed, members, nil, map[*placed]int{end: 2}, map[*placed]int{source: 1})
		if !errors.Is(err, ctx.Err()) || r.placedJoin || r.end != end || r.start != source || members[end] != 1 || removed[0] || removed[1] {
			t.Fatalf("保护箱口或取消语义被改写 %v", err)
		}
	}
}
