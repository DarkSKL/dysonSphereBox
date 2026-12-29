package build

// 文件职责：验证记录编辑与旧两次深拷贝的结果相同。使用：检查参数、共享指针、失败与并发隔离。边界：不依赖工作流顺序来防止串写。

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"sync"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/utils/exact"
)

// TestRecordEditIsolation 职责：比较完整恢复与单副本提交。使用：同一上游草案同时发布多个速率图。边界：原始标记、预览身份和关系索引不得被改写。
func TestRecordEditIsolation(t *testing.T) {
	source := []blueprint.Building{
		{Index: 0, ItemID: 2001, ModelIndex: 35, InputObjIdx: -1, OutputObjIdx: 1, Parameters: []int32{1, 2}},
		{Index: 1, ItemID: 2001, ModelIndex: 35, InputObjIdx: -1, OutputObjIdx: -1},
	}
	head := &placed{record: source[0], productionRate: &ProductionRateAnnotation{BuildingIndex: -1, ItemID: 1101, DisplayedRatePerMinute: 60, configuredRate: exact.Int(60)}}
	tail := &placed{record: source[1], input: head}
	head.output = tail
	logistics := &LogisticsSummary{Checks: []LogisticsCheck{{RuleID: "previous"}}}
	surface := newPlanarRuleEncoding()
	assembly := &assemblySnapshotData{
		evidence:    &finalizationEvidence{all: []*placed{head, tail}, logistics: logistics},
		coaterLinks: map[int][]*placed{0: {head, tail}}, previewEntities: map[*placed]string{head: "belt"},
		connectedPowerEncoding: surface, surfaceBusEncoding: surface,
	}
	draft := GeometryDraft{&geometryDraftData{assembly: AssemblySnapshot{assembly}, phase: geometryPrioritiesCommitted, records: source, surface: surface}}
	ctx := t.Context()
	work, err := restoreGeometry(ctx, draft, geometryPrioritiesCommitted)
	if err != nil {
		t.Fatal(err)
	}
	if err := work.builder.finalizeProductionRateAnnotations(work.records); err != nil {
		t.Fatal(err)
	}
	expected, err := freezeGeometryWork(ctx, work, geometryRatesAnnotated)
	if err != nil {
		t.Fatal(err)
	}
	copies := make([]GeometryDraft, 6)
	var wg sync.WaitGroup
	for i := range copies {
		wg.Add(1)
		go func() {
			defer wg.Done()
			next, err := AnnotateGeometryRates(ctx, draft)
			if err != nil {
				t.Error(err)
				return
			}
			copies[i] = next
		}()
	}
	wg.Wait()
	if t.Failed() {
		return
	}
	for _, copy := range copies {
		n := copy.data
		a := n.assembly.data
		e := a.evidence
		p, q := e.all[0], e.all[1]
		if n.phase != geometryRatesAnnotated || !reflect.DeepEqual(n.records, expected.data.records) || !reflect.DeepEqual(e.logistics, expected.data.assembly.data.evidence.logistics) || !reflect.DeepEqual(e.all, expected.data.assembly.data.evidence.all) {
			t.Fatal("记录编辑与完整复制的结果不一致")
		}
		if n.surface == surface || n.surface != a.surfaceBusEncoding || n.surface != a.connectedPowerEncoding || p == head || q == tail || p.output != q || q.input != p || a.coaterLinks[0][0] != p || a.previewEntities[p] != "belt" {
			t.Fatal("深拷贝未保留引用关系")
		}
		n.records[0].Parameters[0] = -1
		p.record.Parameters[0] = -2
		e.logistics.Checks[0].RuleID = "private"
	}
	if !slices.Equal(source[0].Parameters, []int32{1, 2}) || head.productionRate.BuildingIndex != -1 || len(logistics.Checks) != 1 || logistics.Checks[0].RuleID != "previous" {
		t.Fatal("子分支改动了冻结源")
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := AnnotateGeometryRates(ctx, draft); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消被吞掉 %v", err)
	}
	if _, err := BindGeometryCargo(t.Context(), draft); err == nil {
		t.Fatal("逆序执行货物步骤被接受")
	}
	head.productionRate.configuredRate = exact.Int(0)
	if _, err := AnnotateGeometryRates(t.Context(), draft); err == nil {
		t.Fatal("无效带速标注未被拒绝")
	}
}

// TestPreserveLatitudeRange 职责：精修必须保留用户已有起点和全部已核准纬度。使用：直接比较正式计划。边界：未知或更窄的范围不代表原图仍可用。
func TestPreserveLatitudeRange(t *testing.T) {
	low, high, less, more := -15., 16., -16., 18.
	original := &SurfacePlan{AnchorLatitudeGrid: 2, SafeLatitudeMinDegrees: &low, SafeLatitudeMaxDegrees: &high}
	widened := &SurfacePlan{AnchorLatitudeGrid: 2, SafeLatitudeMinDegrees: &less, SafeLatitudeMaxDegrees: &more}
	if !preservesLatitudeRange(widened, original) || preservesLatitudeRange(original, widened) || preservesLatitudeRange(nil, original) || !preservesLatitudeRange(nil, nil) {
		t.Fatal("未覆盖原始范围")
	}
	widened.AnchorLatitudeGrid++
	if preservesLatitudeRange(widened, original) {
		t.Fatal("更换原始起点未被识别")
	}
}
