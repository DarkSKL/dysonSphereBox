package planet

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"DysonSphereBox/helper/quant"
)

func TestFastDirectTemplateTimeoutDoesNotBlockFullSearch(t *testing.T) {
	ctx := WithTemplateCache(t.Context())
	cache := &sync.Map{}
	calls := 0
	build := func() moduleTemplate {
		calls++
		return moduleTemplate{err: context.DeadlineExceeded}
	}
	const key = "shape"
	quick, cancel := context.WithTimeoutCause(ctx, 25*time.Millisecond, errFastSitePairWindow)
	defer cancel()
	got, _ := buildFastDirectTemplateOnce(quick, cache, key, 2, func() moduleTemplate {
		<-quick.Done()
		return build()
	})
	if !errors.Is(got.err, context.DeadlineExceeded) {
		t.Fatalf("快试应报告时窗耗尽: %v", got.err)
	}
	got, started := buildFastDirectTemplateOnce(ctx, cache, key, 2, build)
	if started || calls != 1 || !errors.Is(got.err, context.DeadlineExceeded) {
		t.Fatalf("同形状快试未复用: started=%v calls=%d error=%v", started, calls, got.err)
	}
	_, started = buildTemplateOnce(ctx, cache, templateBuildKey{key, 2, "direct"}, key, false, func() moduleTemplate {
		return moduleTemplate{}
	})
	if !started {
		t.Fatal("快试耗尽不应阻断完整搜索")
	}
	got, started = buildFastDirectTemplateOnce(ctx, cache, key, 2, build)
	if started || got.err != nil {
		t.Fatalf("快试记忆不应挡住已完成形状: started=%v error=%v", started, got.err)
	}
}

func TestPreferSiblingPairRequiresParallelIdenticalRecipes(t *testing.T) {
	groups := [][]int{{0, 1, 2}, {0, 1}}
	rows := []quant.Production{
		{RecipeID: 1, MachineID: 2315, MachineCount: 32},
		{RecipeID: 104, MachineID: 2304, MachineCount: 32},
		{RecipeID: 104, MachineID: 2304, MachineCount: 32},
	}
	branch := directModules{{1: 480, 2: 480}, {0: 480}, {0: 480}}
	chain := directModules{{1: 480}, {0: 480, 2: 480}, {1: 480}}
	if !preferSiblingPair(branch, groups, rows) || preferSiblingPair(chain, groups, rows) {
		t.Fatal("只应提前验证拥有相同下游工序的并列分叉")
	}
	rows[2].MachineCount = 31
	if preferSiblingPair(branch, groups, rows) {
		t.Fatal("不同配置的支路应保持原组合顺序")
	}
}

func TestFastDirectTemplateDoesNotRememberParentInterruption(t *testing.T) {
	ctx := WithTemplateCache(t.Context())
	for _, interruption := range []error{context.Canceled, context.DeadlineExceeded} {
		t.Run(interruption.Error(), func(t *testing.T) {
			cache := &sync.Map{}
			parent, cancel := context.WithCancelCause(ctx)
			quick, stop := context.WithTimeoutCause(parent, time.Second, errFastSitePairWindow)
			defer stop()
			buildFastDirectTemplateOnce(quick, cache, "shape", 2, func() moduleTemplate {
				cancel(interruption)
				return moduleTemplate{err: interruption}
			})
			_, started := buildFastDirectTemplateOnce(ctx, cache, "shape", 2, func() moduleTemplate {
				return moduleTemplate{}
			})
			if !started {
				t.Fatal("上级中断不应阻断另一处快试")
			}
		})
	}
}
