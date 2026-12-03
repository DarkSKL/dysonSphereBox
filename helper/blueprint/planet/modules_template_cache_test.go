package planet

// 职责：验证同键执行与选档缓存边界；使用：轻量并发回归；边界：星面放置由真实蓝图用例覆盖。

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"DysonSphereBox/helper/blueprint"
)

// TestTemplateBuildCoordination 职责：确认预取和主流程共享同键工作；使用：并发去重回归；边界：取消等待者不会取消执行者，完整模式单独生成。
func TestTemplateBuildCoordination(t *testing.T) {
	ctx, cancel := context.WithTimeout(WithTemplateCache(t.Context()), 5*time.Second)
	defer cancel()
	cache := &sync.Map{}
	key := templateBuildKey{"shape", 2, "quick"}
	started := make(chan struct{})
	finish := make(chan struct{})
	release := sync.OnceFunc(func() { close(finish) })
	defer release()
	first := make(chan moduleTemplate, 1)
	go func() {
		result, _ := buildTemplateOnce(ctx, cache, key, key.shape, true, func() moduleTemplate {
			close(started)
			<-finish
			return moduleTemplate{}
		})
		first <- result
	}()
	<-started
	waiterCtx, cancelWaiter := context.WithCancel(ctx)
	defer cancelWaiter()
	waiter := make(chan moduleTemplate, 1)
	go func() {
		result, _ := buildTemplateOnce(waiterCtx, cache, key, key.shape, false, func() moduleTemplate {
			return moduleTemplate{err: errors.New("意外重复执行")}
		})
		waiter <- result
	}()
	joined := make(chan moduleTemplate, 1)
	go func() {
		result, _ := buildTemplateOnce(ctx, cache, key, key.shape, false, func() moduleTemplate {
			return moduleTemplate{err: errors.New("意外重复执行")}
		})
		joined <- result
	}()
	metricsReady := time.NewTicker(time.Millisecond)
	defer metricsReady.Stop()
	for TemplateCacheMetrics(ctx).Waits != 2 {
		select {
		case <-ctx.Done():
			t.Fatal("没有观察到同键等待")
		case <-metricsReady.C:
		}
	}
	full := templateBuildKey{"full/shape", 2, "full"}
	result, executed := buildTemplateOnce(ctx, cache, full, full.shape, false, func() moduleTemplate { return moduleTemplate{} })
	if !executed || result.err != nil {
		t.Fatalf("完整模式须独立执行，执行 %v，结果 %v", executed, result.err)
	}
	cancelWaiter()
	if result := <-waiter; !errors.Is(result.err, context.Canceled) {
		t.Fatalf("取消等待者后得到 %v", result.err)
	}
	release()
	if lead, shared := <-first, <-joined; lead.err != nil || shared.err != nil {
		t.Fatalf("主执行与等待者没有获得同一结果：%v，%v", lead.err, shared.err)
	}
	if got := TemplateCacheMetrics(ctx); got.Requests != 4 || got.Waits != 2 || got.Starts != 2 {
		t.Fatalf("协调计数不符：%+v", got)
	}
}

// TestTemplateBuildSession 职责：核对跨任务只共享成功形状与容量；使用：同档连续订单回归；边界：短窗取消、惰性备用形状和新档均重新执行。
func TestTemplateBuildSession(t *testing.T) {
	session := NewTemplateSession()
	key := templateBuildKey{"shape", 2, "quick"}
	shape := moduleTemplate{document: blueprint.Document{Buildings: []blueprint.Building{{ItemID: 2302}}}}
	ctx := WithTemplateSession(t.Context(), session)
	first := WithTemplateCache(ctx)
	buildTemplateOnce(first, &sync.Map{}, key, key.shape, true, func() moduleTemplate { return moduleTemplate{err: context.DeadlineExceeded} })
	buildTemplateOnce(first, &sync.Map{}, key, key.shape, false, func() moduleTemplate { return shape })
	second := WithTemplateCache(ctx)
	result, started := buildTemplateOnce(second, &sync.Map{}, key, key.shape, false, func() moduleTemplate {
		return moduleTemplate{err: errors.New("跨任务未复用")}
	})
	if started || len(result.document.Buildings) != 1 || TemplateCacheMetrics(second).SessionHits != 1 {
		t.Fatalf("跨任务缓存未命中：%+v", TemplateCacheMetrics(second))
	}
	key.shape = "alternate"
	shape.alternative = func(context.Context) moduleTemplate { return moduleTemplate{} }
	session.store(key, shape)
	if _, found := session.load(key); found {
		t.Fatal("备用形状的惰性状态跨任务泄漏")
	}
	key.shape = "large"
	shape.alternative = nil
	shape.document.Buildings = make([]blueprint.Building, 1<<16)
	session.store(key, shape)
	if _, found := session.load(key); found {
		t.Fatal("选档缓存接受超过预算的形状")
	}
}
