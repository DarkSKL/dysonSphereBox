package requestcache

// 文件职责：验证快照冷却、后台并发、失效和会话隔离。
// 使用：go test ./core/requestcache。
// 边界：网络由可控的读取函数替代，时间由测试推进。

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// cacheFixture 职责：提供可推进的缓存时钟；使用：快照测试复用；边界：只有测试改变时间。
func cacheFixture(t *testing.T) (*Cache, Scope, Method, *atomic.Int64) {
	t.Helper()
	cache := New(8, 1024)
	scope := Scope{ID: "session", Context: t.Context()}
	method := Method{Name: "detail", Target: "1", CacheFor: time.Minute, RevalidateAfter: 15 * time.Second, ShareRequest: true}
	elapsed := &atomic.Int64{}
	started := time.Now()
	cache.now = func() time.Time { return started.Add(time.Duration(elapsed.Load())) }
	return cache, scope, method, elapsed
}

// readBody 职责：为测试断言同步交付内容；使用：正常首读与快照命中；边界：不等待后台重验。
func readBody(t *testing.T, cache *Cache, scope Scope, method Method, want string, load func(context.Context) (Result, error)) Result {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	result, err := cache.Read(ctx, scope, method, false, load)
	if err != nil || string(result.Data) != want {
		t.Fatalf("Read = %q, %v; want %q", result.Data, err, want)
	}
	return result
}

// awaitValue 职责：读取协程结果；使用：等待测试中的确定信号；边界：超时报告失败。
func awaitValue[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(3 * time.Second):
		t.Fatal("等待后台读取超时")
		var zero T
		return zero
	}
}

// awaitIdle 职责：等待已调度的重验交付结果；使用：断言未发事件的分支；边界：仅在测试中查看锁保护的状态。
func awaitIdle(t *testing.T, cache *Cache, scope Scope, method Method) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		cache.mu.Lock()
		current := cache.queries[queryKey{scope.key(), method.Name, method.Parameters}]
		busy := current != nil && (current.background || current.users != 0)
		cache.mu.Unlock()
		if !busy {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("缓存读取未结束")
}

// TestReadRevalidatesOnce 职责：覆盖真实读取时间、快照复用和在途合并；使用：验证后台事件只报告内容变化；边界：仅回读在标脏或过期后均不联网。
func TestReadRevalidatesOnce(t *testing.T) {
	cache, scope, method, elapsed := cacheFixture(t)
	updates := make(chan Update, 8)
	cache.SetOnUpdate(func(update Update) { updates <- update })
	first := func(context.Context) (Result, error) {
		return Result{Data: []byte("旧"), FreshFor: method.CacheFor}, nil
	}
	initial := readBody(t, cache, scope, method, "旧", first)
	noNetwork := func(context.Context) (Result, error) {
		t.Error("读取不应联网")
		return Result{}, errors.New("unexpected read")
	}
	elapsed.Store(int64(14 * time.Second))
	hit := readBody(t, cache, scope, method, "旧", noNetwork)
	if !hit.FetchedAt.Equal(initial.FetchedAt) {
		t.Fatal("缓存命中修改了真实联网时刻")
	}

	elapsed.Store(int64(15 * time.Second))
	started, release := make(chan struct{}), make(chan struct{})
	load := func(ctx context.Context) (Result, error) {
		close(started)
		select {
		case <-release:
			return Result{Data: []byte("新"), FreshFor: method.CacheFor}, nil
		case <-ctx.Done():
			return Result{}, ctx.Err()
		}
	}
	readBody(t, cache, scope, method, "旧", load)
	awaitValue(t, started)
	for range 12 {
		readBody(t, cache, scope, method, "旧", noNetwork)
	}
	forced := make(chan Result, 1)
	go func() {
		result, err := cache.Read(t.Context(), scope, method, true, noNetwork)
		if err != nil {
			t.Error(err)
		}
		forced <- result
	}()
	deadline := time.Now().Add(3 * time.Second)
	for {
		cache.mu.Lock()
		joined := cache.queries[queryKey{scope.key(), method.Name, method.Parameters}].users == 2
		cache.mu.Unlock()
		if joined {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("强刷没有等待同一查询")
		}
		time.Sleep(time.Millisecond)
	}
	close(release)
	event := awaitValue(t, updates)
	if event != (Update{SessionKey: scope.ID, API: method.Name, Target: method.Target}) {
		t.Fatalf("事件字段错误：%+v", event)
	}
	if result := awaitValue(t, forced); string(result.Data) != "新" {
		t.Fatalf("强刷结果错误：%q", result.Data)
	}
	awaitIdle(t, cache, scope, method)

	cache.MarkStale(scope, method.Name)
	snapshot := method
	snapshot.SnapshotOnly = true
	readBody(t, cache, scope, snapshot, "新", noNetwork)
	elapsed.Store(int64(16 * time.Second))
	readBody(t, cache, scope, method, "新", func(context.Context) (Result, error) {
		return Result{Data: []byte("新"), FreshFor: method.CacheFor}, nil
	})
	awaitIdle(t, cache, scope, method)
	if renewed := readBody(t, cache, scope, method, "新", noNetwork); !renewed.FetchedAt.Equal(initial.FetchedAt.Add(16 * time.Second)) {
		t.Fatal("相同内容未静默续期")
	}
	elapsed.Store(int64(76 * time.Second))
	if _, err := cache.Read(t.Context(), scope, snapshot, false, noNetwork); !errors.Is(err, ErrSnapshotMissing) {
		t.Fatalf("过期快照返回 %v", err)
	}
	if len(updates) != 0 {
		t.Fatal("相同内容错误发布了变更事件")
	}
}

// TestRevalidateFailureAndRemoval 职责：验证临时失败、退避和下架行为；使用：论坛详情的后台重验回归；边界：不模拟真实 HTTP。
func TestRevalidateFailureAndRemoval(t *testing.T) {
	cache, scope, method, elapsed := cacheFixture(t)
	updates := make(chan Update, 8)
	cache.SetOnUpdate(func(update Update) { updates <- update })
	readBody(t, cache, scope, method, "正文", func(context.Context) (Result, error) {
		return Result{Data: []byte("正文"), FreshFor: method.CacheFor}, nil
	})
	cache.MarkStale(scope, method.Name)
	readBody(t, cache, scope, method, "正文", func(context.Context) (Result, error) {
		return Result{}, errors.New("离线")
	})
	awaitIdle(t, cache, scope, method)
	if len(updates) != 0 {
		t.Fatal("临时失败错误发布了变更事件")
	}
	remove := func(context.Context) (Result, error) {
		return Result{Removed: true}, errors.New("已下架")
	}
	readBody(t, cache, scope, method, "正文", remove)
	awaitIdle(t, cache, scope, method)
	if len(updates) != 0 {
		t.Fatal("退避期内联网")
	}
	elapsed.Store(int64(5 * time.Second))
	readBody(t, cache, scope, method, "正文", remove)
	if event := awaitValue(t, updates); !event.Removed {
		t.Fatalf("缺少下架事件：%+v", event)
	}
	method.SnapshotOnly = true
	if _, err := cache.Read(t.Context(), scope, method, false, remove); !errors.Is(err, ErrSnapshotMissing) {
		t.Fatalf("下架后仍有快照：%v", err)
	}
}

// TestRevalidationIsScoped 职责：验证会话取消与重新进入隔离；使用：切号与退出回归；边界：旧会话响应不能覆盖新快照或发事件。
func TestRevalidationIsScoped(t *testing.T) {
	cache, scope, method, _ := cacheFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	old := Scope{ID: scope.ID, Context: ctx}
	updates := make(chan Update, 8)
	cache.SetOnUpdate(func(update Update) { updates <- update })
	readBody(t, cache, old, method, "旧会话", func(context.Context) (Result, error) {
		return Result{Data: []byte("旧会话"), FreshFor: method.CacheFor}, nil
	})
	cache.MarkStale(old, method.Name)
	started, finished := make(chan struct{}), make(chan struct{})
	readBody(t, cache, old, method, "旧会话", func(work context.Context) (Result, error) {
		close(started)
		<-work.Done()
		close(finished)
		return Result{Data: []byte("旧会话的迟到结果"), FreshFor: method.CacheFor}, nil
	})
	awaitValue(t, started)
	cancel()
	awaitValue(t, finished)
	readBody(t, cache, scope, method, "新会话", func(context.Context) (Result, error) {
		return Result{Data: []byte("新会话"), FreshFor: method.CacheFor}, nil
	})
	awaitIdle(t, cache, old, method)
	if len(updates) != 0 {
		t.Fatal("取消的会话错误发布了变更事件")
	}
}
