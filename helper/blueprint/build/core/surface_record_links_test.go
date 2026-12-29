package build

// 文件职责：验证只读带图及供电位置的生命周期和游戏语义；边界：不以缓存命中代替真实几何校验。

import (
	"context"
	"errors"
	"slices"
	"testing"

	"DysonSphereBox/helper/blueprint"
)

// TestRecordLinksScope 检查合流末写、非带输入保护、稀疏编号和嵌套快照的恢复。
func TestRecordLinksScope(t *testing.T) {
	records := []blueprint.Building{
		{Index: 7, ItemID: 2001, InputObjIdx: -1, OutputObjIdx: 2},
		{Index: 2, ItemID: 2001, InputObjIdx: -1, OutputObjIdx: 5},
		{Index: 9, ItemID: 2002, InputObjIdx: 5, OutputObjIdx: 2},
		{Index: 5, ItemID: 2103, InputObjIdx: -1, OutputObjIdx: 7},
	}
	encoding := newPlanarRuleEncoding()
	restore, err := encoding.beginPositionSnapshot(records)
	if err != nil {
		t.Fatal(err)
	}
	links := encoding.recordLinks(records)
	if !slices.Equal(links.incoming, []int32{-1, 9, 5, -1}) || links.belts != 3 || records[1].InputObjIdx != -1 {
		t.Fatalf("预览回填不正确或污染原记录 %v", links.incoming)
	}
	if encoding.recordLinks(records) != links || encoding.recordLinks(records[:2]) == links {
		t.Fatal("快照未按首记录和长度隔离")
	}
	other := slices.Clone(records)
	other[2].OutputObjIdx = -1
	inner, err := encoding.beginPositionSnapshot(other)
	if err != nil {
		t.Fatal(err)
	}
	if encoding.recordLinks(other).incoming[1] != 7 {
		t.Fatal("内层快照复用了外层带输入")
	}
	inner()
	if encoding.recordLinks(records) != links {
		t.Fatal("内层结束后外层快照丢失")
	}
	restore()
	records[2].OutputObjIdx = -1
	if encoding.recordLinks(records).incoming[1] != 7 {
		t.Fatal("修改后读到了旧快照")
	}
}

// TestBeltRulesRejectInvalidRecords 原始引用、预览重叠及取消应各自触发原错误。
func TestBeltRulesRejectInvalidRecords(t *testing.T) {
	encoding := newPlanarRuleEncoding()
	records := []blueprint.Building{
		{Index: 0, ItemID: 2001, ModelIndex: 35, InputObjIdx: -1, OutputObjIdx: 1},
		{Index: 1, ItemID: 2001, ModelIndex: 35, InputObjIdx: 99, OutputObjIdx: -1},
	}
	restore, err := encoding.beginPositionSnapshot(records)
	if err != nil {
		t.Fatal(err)
	}
	defer restore()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	assertCode := func(err error, code string) {
		t.Helper()
		var failure *blueprint.Error
		if !errors.As(err, &failure) || failure.Code != code {
			t.Fatalf("期望 %s，得到 %v", code, err)
		}
	}
	assertCode(encoding.validateDenseBeltNodes(ctx, records), "GEN_E_DENSITY_MERGE")
	assertCode(encoding.validateBeltDistancesContext(ctx, records), "GEN_E_SURFACE_ROUTING")
	cancel()
	assertCode(encoding.validateDenseBeltNodes(ctx, records), "GEN_E_TIMEOUT")
	assertCode(encoding.validateBeltDistancesContext(ctx, records), "GEN_E_TIMEOUT")
}

// TestLabPowerCenters 堆叠站沿实际支撑链取地面接电点，无效槽位不能通过。
func TestLabPowerCenters(t *testing.T) {
	records := []blueprint.Building{
		{Index: 9, ItemID: 2901, RecipeID: 9, InputObjIdx: -1},
		{Index: 3, ItemID: 2901, RecipeID: 9, InputObjIdx: 9, InputToSlot: 14, InputFromSlot: 15, LocalOffset: blueprint.Point{Z: labLayerStep}},
	}
	positions := []vector{{x: 1}, {x: 1, z: labLayerStep}}
	centers, err := finalPowerConsumerCenters(t.Context(), records, positions)
	if err != nil || centers[1] != positions[0] || positions[1].z != labLayerStep {
		t.Fatalf("研究站接电位置错误或改动了世界端点 %v %v", centers, err)
	}
	records[1].InputFromSlot = 0
	if _, err := finalPowerConsumerCenters(t.Context(), records, positions); err == nil {
		t.Fatal("错误堆叠槽位未被拦截")
	}
}

// BenchmarkRecordLinks 测量大批连续编号的索引建表开销。
func BenchmarkRecordLinks(b *testing.B) {
	records := make([]blueprint.Building, 10000)
	for i := range records {
		records[i] = blueprint.Building{Index: int32(i), ItemID: 2001, InputObjIdx: -1, OutputObjIdx: int32(i + 1)}
	}
	encoding := newPlanarRuleEncoding()
	b.ReportAllocs()
	for b.Loop() {
		encoding.recordLinks(records)
	}
}
