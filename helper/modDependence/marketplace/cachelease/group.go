package cachelease

// 文件职责：串行化同一归档缓存目标的读取和发布。
// 使用：框架与模组准备阶段共用；等待方可取消。
// 边界：只协调当前进程内同一路径的请求，不持全局锁执行 I/O。

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// Group 职责：记录正被使用的缓存路径。使用：包级零值实例。边界：所有使用者离开后释放记录。
type Group struct {
	mu      sync.Mutex
	entries map[string]*lease
}

// lease 职责：记录路径的使用者和排他许可。使用：为每个活动路径创建。边界：引用数量由 Group 的互斥锁保护。
type lease struct {
	acquired chan struct{}
	users    int
	// failure 职责：传递本轮下载的共同失败。使用：仅交给已排队请求；边界：后续请求可立即开启新一轮。
	failure    error
	source     string
	generation uint64
}

// Lock 职责：等待独占的缓存访问权。使用：在读取旧缓存前调用，验证或发布结束后释放。边界：等待取消时不影响已有持有者，可传入所有等待方共享的下载失败。
func (g *Group) Lock(ctx context.Context, target, source string) (func(error), error) {
	target = filepath.Clean(target)
	if runtime.GOOS == "windows" {
		target = strings.ToLower(target)
	}
	g.mu.Lock()
	if g.entries == nil {
		g.entries = make(map[string]*lease)
	}
	entry := g.entries[target]
	if entry == nil {
		entry = &lease{acquired: make(chan struct{}, 1)}
		g.entries[target] = entry
	}
	entry.users++
	generation := entry.generation
	g.mu.Unlock()
	release := func(owned bool, failure error) {
		g.mu.Lock()
		defer g.mu.Unlock()
		if failure != nil {
			entry.failure = failure
			entry.source = source
			entry.generation++
		}
		if owned {
			<-entry.acquired
		}
		entry.users--
		if entry.users == 0 {
			delete(g.entries, target)
		}
	}
	select {
	case entry.acquired <- struct{}{}:
		g.mu.Lock()
		var failure error
		if generation != entry.generation && source == entry.source {
			failure = entry.failure
		}
		g.mu.Unlock()
		if err := ctx.Err(); err != nil {
			release(true, nil)
			return nil, err
		}
		if failure != nil {
			release(true, nil)
			return nil, failure
		}
		return func(failure error) { release(true, failure) }, nil
	case <-ctx.Done():
		release(false, nil)
		return nil, ctx.Err()
	}
}
