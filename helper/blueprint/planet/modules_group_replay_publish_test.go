package planet

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

// TestGroupReplayPublishesOnlyVerifiedPlacement 复放群组拼成的几何不能在成品验收前共享，失败后释放额度，成功后同合同才可重用。
func TestGroupReplayPublishesOnlyVerifiedPlacement(t *testing.T) {
	var cache manufacturingPlacementCache
	key := manufacturingPlacementKey{planetID: 1103, seal: [32]byte{9}}
	objects := []Object{{Module: "来自两个经实摆的制造工区"}}
	trial := &moduleSubdivision{usedGroupReplay: true}
	for _, verified := range []bool{false, true} {
		trial.stageManufacturingPlacement(&cache, key, objects, nil, "", 2, 2, false, manufacturingPrefix{})
		if _, ok := cache.lookup(key); ok || trial.pendingFast == nil || cache.pending <= 0 {
			t.Fatal("尚未完成验收的群组被提前发布，或未暂存")
		}
		cache.finishFast(trial.pendingFast, verified)
		trial.pendingFast = nil
		got, ok := cache.lookup(key)
		if cache.pending != 0 || ok != verified || ok && (!reflect.DeepEqual(got.objects, objects) || got.directGroups != 2) {
			t.Fatalf("是否通过=%t，缓存=%+v，待确认额度=%d", verified, got, cache.pending)
		}
	}
	shifted := key
	shifted.seal[0]++
	if _, ok := cache.lookup(shifted); ok {
		t.Fatal("不同矿区或制造组不应借用已验整星几何")
	}
}

// TestManufacturingPlacementPublishRejectsTerminalMove 避免把末端移杆后通过的全图用于原始暂存几何。
func TestManufacturingPlacementPublishRejectsTerminalMove(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := ProductionResult{Result: Result{Blueprint: "真实回执示例"}}
	if !resultCanPublishManufacturing(ctx, result, nil) {
		t.Fatal("有效成品不能发布")
	}
	result.terminalPoleShift = true
	if resultCanPublishManufacturing(ctx, result, nil) {
		t.Fatal("末端移杆后的原几何不应发布")
	}
	result.terminalPoleShift = false
	if resultCanPublishManufacturing(ctx, result, errors.New("实装供电不足")) {
		t.Fatal("后置失败的回执不应发布")
	}
	cancel()
	if resultCanPublishManufacturing(ctx, result, nil) {
		t.Fatal("取消后不应提交回执")
	}
}

// TestManufacturingPrefixCapacityFallsBackToExact 已满存储可替换同星旧精确记录，但未终检不能授予跨档前缀。
func TestManufacturingPrefixCapacityFallsBackToExact(t *testing.T) {
	original := manufacturingPlacementKey{planetID: 5103, seal: [32]byte{1}}
	next := manufacturingPlacementKey{planetID: 5103, seal: [32]byte{2}}
	var cache manufacturingPlacementCache
	cache.entries = map[manufacturingPlacementSlot]manufacturingPlacement{original.slot(): {key: original, bytes: 4096}}
	cache.bytes = manufacturingPlacementLimit - 512
	trial := &moduleSubdivision{}
	trial.stageManufacturingPlacement(&cache, next, []Object{{Module: "exact fallback"}}, nil, "", 0, 0, false, manufacturingPrefix{rows: 1, seal: [32]byte{9}})
	got, ok := cache.lookup(next)
	if !ok || got.prefix.rows != 0 || len(got.objects) != 1 || got.objects[0].Module != "exact fallback" ||
		cache.capacityRejects() != 1 || trial.pendingFast != nil || cache.pending != 0 {
		t.Fatalf("full cache should retain only the normal exact contract: %+v %+v", got, trial.pendingFast)
	}
}

// TestManufacturingPrefixIsBoundToTask 不从进程环境或其它普通任务取得前缀复放许可。
func TestManufacturingPrefixIsBoundToTask(t *testing.T) {
	ordinary := WithTemplateCache(t.Context())
	expansion := WithManufacturingPrefixReplay(WithTemplateCache(t.Context()))
	if manufacturingPrefixEnabled(ordinary) || !manufacturingPrefixEnabled(expansion) || manufacturingPrefixEnabled(WithTemplateCache(t.Context())) {
		t.Fatal("cross-tier witness option leaked to an ordinary task")
	}
}
