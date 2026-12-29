package build

// 文件职责：为冻结证据的稀疏更新建立与全量恢复相互独立的对照。
// 使用：检查错序、取消、重复引用、图外引用、真实配送端点及纬区重算；边界：不得把临时变更写入上一个草稿。

import (
	"context"
	"reflect"
	"sync"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// TestSeedEntitiesRepeatedGraph 职责：验证两次预登记、多入口、循环和图外指针共享；使用：先以通用复制器进入图，再批量复制；边界：空指针和重复节点不计重复实体。
func TestSeedEntitiesRepeatedGraph(t *testing.T) {
	a, b, d, e := &placed{}, &placed{}, &placed{}, &placed{}
	a.output, b.input = b, a
	b.record.Parameters = []int32{23}
	d.input, d.output, e.input = b, e, d
	c := newFinalizationCloner()
	copyNode := func(p *placed) *placed { return copyFinalizationPointer(c, p, c.buildPlaced) }
	first := copyNode(a)
	c.seedPlacedGraph([]*placed{nil, b, d, a, d})
	c.seedPlacedGraph([]*placed{e, d, nil})
	second := copyNode(d)
	if first == a || first.output == b || second == d || first.output != second.input || first.output.input != first || second.output == e || second.output.input != second || copyNode(b) != first.output || copyNode(e) != second.output || copyNode(nil) != nil {
		t.Fatal("实体复制丢失指针身份或回指关系")
	}
	first.output.record.Parameters[0] = 97
	if b.record.Parameters[0] != 23 {
		t.Fatal("参数写入了原图")
	}
	original := &builder{all: []*placed{d, a, d, nil, b}}
	graph := captureFinalizationEvidence(original, newFinalizationCloner())
	if graph.all[0] != graph.all[2] || graph.all[3] != nil || graph.all[0].input != graph.all[4] || graph.all[1].output != graph.all[4] {
		t.Fatal("预登记过滤序列破坏身份")
	}
}

// TestFrozenFlyBinding 职责：按规范边逐个绑定配送端点并核验隔离；使用：并发读同一前置图；边界：后续恢复可变副本仍须切断别名。
func TestFrozenFlyBinding(t *testing.T) {
	link := &placed{record: blueprint.Building{ItemID: 2001}}
	box := &placed{record: blueprint.Building{ItemID: 2101}}
	delivery := &placed{record: blueprint.Building{ItemID: 2107, FilterID: 1001}}
	endpoint := &flyTransportEndpoint{item: 1001, input: true, rate: exact.Int(24), link: link, box: box, delivery: delivery}
	graph := &quant.FlowGraph{Nodes: []quant.FlowNode{{Kind: "production", ID: "p", ProductionIndex: 0}}, Edges: []quant.FlowEdge{{ID: "x", FlowKind: "external-input", TargetNodeID: "p", SourceNodeID: "raw", ItemID: 1001, RatePerMinute: 24}}}
	policy := &assemblyPolicy{mode: 2, records: recordFly}
	facts := &finalizationEvidence{all: []*placed{link, box, delivery}, logistics: &LogisticsSummary{beltCapacity: exact.Int(360)}, flowGraph: graph, flyEndpoints: []*flyTransportEndpoint{endpoint}, policy: policy}
	draft := GeometryDraft{&geometryDraftData{assembly: AssemblySnapshot{&assemblySnapshotData{evidence: facts, policy: policy}}, phase: geometryRangeComputed}}
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			next, err := BindGeometryTransport(t.Context(), draft)
			if err != nil {
				t.Error(err)
				return
			}
			e := next.data.assembly.data.evidence
			if e == facts || len(e.transportRoutes) != 1 || e.transportRoutes[0].end != link || e.transportRoutes[0].boundary != delivery || next.EstimatedBytes() <= draft.EstimatedBytes() {
				t.Error("路线与冻结端点或内存预算不匹配")
				return
			}
			copy := e.validationView(newFinalizationCloner())
			if copy.transportRoutes[0].end == link || copy.transportRoutes[0].end != copy.all[0] {
				t.Error("独占副本未正确重绑")
			}
			copy.transportRoutes[0].end.record.ItemID = 2002
		}()
	}
	wg.Wait()
	if facts.transportRoutes != nil || draft.data.phase != geometryRangeComputed || link.record.ItemID != 2001 {
		t.Fatal("配送绑定修改了原快照")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if next, err := BindGeometryTransport(ctx, draft); err == nil || next.data != nil {
		t.Fatal("取消后发布了配送线路")
	}
	if _, err := AnnotateGeometryRates(t.Context(), draft); err == nil {
		t.Fatal("速率标注未拒绝错误阶段")
	}
}

// TestFrozenRangeAndEmptyRates 职责：对照完整旧阶段读写的结果以及共用表面的绑定；使用：小区域与带接点缺席时；边界：不把新增检查、标注和纬度范围写回上游。
func TestFrozenRangeAndEmptyRates(t *testing.T) {
	noPower := false
	req := Request{Density: densityStandard, Setting: Setting{NeedPower: &noPower}, SurfaceLayout: &SurfaceLayout{GridSegment: 200, nativeBand: &surfacePackedBand{low: -2, high: 2}}}
	plan := &SurfacePlan{GridSegment: 200}
	enc := &surfaceEncoding{areas: []blueprint.Area{{Height: 1}}, plan: plan, relocation: &denseSurfaceRelocation{safeAnchors: []int{19}}}
	records := []blueprint.Building{{Num: -102, Index: 0, InputObjIdx: -1, OutputObjIdx: -1, ItemID: 2001, ModelIndex: 35}}
	check := make([]LogisticsCheck, 1, 8)
	check[0].RuleID = "source"
	summary := &LogisticsSummary{Checks: check, RateAnnotations: []ProductionRateAnnotation{{ItemID: 1210}}}
	facts := &finalizationEvidence{all: []*placed{{record: records[0]}}, logistics: summary}
	a := &assemblySnapshotData{evidence: facts, request: req, connectedPowerEncoding: enc, surfaceBusEncoding: enc}
	d := GeometryDraft{&geometryDraftData{phase: geometryCargoBound, assembly: AssemblySnapshot{a}, surface: enc, records: records}}
	reference, err := restoreGeometry(t.Context(), d, geometryCargoBound)
	if err != nil {
		t.Fatal(err)
	}
	if err := reference.builder.finalizeDenseRelocationRange(reference.builder.generationCtx, reference.request, reference.surface, reference.records); err != nil {
		t.Fatal(err)
	}
	next, err := ComputeGeometryRange(t.Context(), d)
	if err != nil {
		t.Fatal(err)
	}
	n := next.data
	if !reflect.DeepEqual(n.surface.plan, reference.surface.plan) || !reflect.DeepEqual(n.surface.relocation, reference.surface.relocation) || !reflect.DeepEqual(n.assembly.data.evidence.logistics, reference.builder.logistics) {
		t.Fatal("纬区或报告与完整副本不一致")
	}
	if n.surface == enc || n.surface.plan == plan || n.surface.relocation == enc.relocation || n.surface != n.assembly.data.connectedPowerEncoding || n.surface != n.assembly.data.surfaceBusEncoding || n.surface.positionSnapshot != nil || n.phase != geometryRangeComputed {
		t.Fatal("投影暂存或共享表面编码没有正确隔离")
	}
	if plan.SafeLatitudeMinDegrees != nil || enc.relocation.safeAnchors[0] != 19 || check[:2][1].RuleID != "" || len(summary.Checks) != 1 || n.bytes <= d.data.bytes {
		t.Fatal("上游纬区、内存或检查清单错误")
	}
	before := *n
	before.phase = geometryPrioritiesCommitted
	last, err := AnnotateGeometryRates(t.Context(), GeometryDraft{&before})
	if err != nil {
		t.Fatal(err)
	}
	rates := last.data.assembly.data.evidence.logistics.RateAnnotations
	if rates == nil || len(rates) != 0 || len(before.assembly.data.evidence.logistics.RateAnnotations) != 1 || last.data.phase != geometryRatesAnnotated {
		t.Fatal("空标注未隔离")
	}
}
