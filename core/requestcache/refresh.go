package requestcache

// 文件职责：执行缓存重验与结果提交。使用：前台与后台复用同一条请求执行路径。边界：会话失效后不发布旧结果，锁外执行加载和更新回调。

import (
	"bytes"
	"context"
	"time"
)

// 职责：在会话上下文执行一次后台重验；使用：Read 已占用重验标记后；边界：退出后释放空查询。
func (cache *Cache) revalidate(current *query, method Method, baseline []byte, load func(context.Context) (Result, error)) (Result, error) {
	defer func() {
		cache.mu.Lock()
		defer cache.mu.Unlock()
		current.background = false
		cache.prune(current)
	}()
	return cache.fetch(current.ctx, current, method, &baseline, load)
}

// 职责：执行真实读取并提交仍有效的结果；使用：前台与后台共用；边界：旧会话、写后失效和已被更新覆盖的响应不发布。
// 逻辑流：1. 记录请求顺序与标脏代次 => 2. 锁外联网 => 3. 锁内提交快照、退避或移除 => 4. 锁外发布变化。
func (cache *Cache) fetch(ctx context.Context, current *query, method Method, baseline *[]byte, load func(context.Context) (Result, error)) (Result, error) {
	cache.mu.Lock()
	if cache.queries[current.key] != current {
		cache.mu.Unlock()
		return Result{}, ErrInvalidated
	}
	current.users++
	current.started++
	order, markVersion := current.started, current.markVersion
	cache.mu.Unlock()
	defer cache.release(current)

	result, err := load(ctx)
	result.FetchedAt = time.Now()
	changed := false
	if err == nil && baseline != nil {
		equal := method.SnapshotEqual
		if equal == nil {
			equal = bytes.Equal
		}
		changed = !equal(*baseline, result.Data)
	}

	cache.mu.Lock()
	var emit func(Update)
	if !current.invalidated && current.ctx.Err() == nil && ctx.Err() == nil && order > current.applied {
		current.applied = order
		switch {
		case err == nil:
			cache.save(current, result, method)
			current.staleMarked = current.markVersion != markVersion
			if changed && current.recent != nil {
				emit = cache.onUpdate
			}
		case result.Removed:
			cache.removeData(current)
			if baseline != nil {
				emit = cache.onUpdate
			}
		case method.RevalidateAfter > 0:
			current.retryAt = result.FetchedAt.Add(5 * time.Second)
		default:
			cache.removeData(current)
		}
	}
	cache.mu.Unlock()
	if emit != nil && current.ctx.Err() == nil {
		emit(Update{SessionKey: current.key.scope.id, API: method.Name, Target: method.Target, Removed: result.Removed})
	}
	return result, err
}

// 职责：交付原查询的独立结果副本；使用：前台调用等待结束后；边界：失效或结束的会话不能交付旧数据。
func (cache *Cache) deliver(caller context.Context, current *query, result Result, err error) (Result, error) {
	if err := caller.Err(); err != nil {
		return Result{}, err
	}
	if err != nil {
		return Result{}, err
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if err := current.ctx.Err(); err != nil {
		return Result{}, err
	}
	if current.invalidated {
		return Result{}, ErrInvalidated
	}
	result.Data = bytes.Clone(result.Data)
	return result, nil
}

// 职责：保存已验证快照和分离的新鲜与过期边界；使用：成功提交时持锁调用；边界：按最近使用顺序淘汰超限条目。
func (cache *Cache) save(current *query, result Result, method Method) {
	cache.removeData(current)
	ttl := min(method.CacheFor, result.FreshFor)
	if ttl <= 0 || cache.maxEntries <= 0 || cache.maxBytes <= 0 || len(result.Data) > cache.maxBytes {
		return
	}
	for cache.recent.Len() >= cache.maxEntries || len(result.Data) > cache.maxBytes-cache.bytes {
		oldest := cache.recent.Back().Value.(*query)
		cache.removeData(oldest)
		cache.prune(oldest)
	}
	current.data = result.Data
	current.fetchedAt = result.FetchedAt
	current.staleAt = result.FetchedAt.Add(method.RevalidateAfter)
	current.expiresAt = result.FetchedAt.Add(ttl)
	current.retryAt = time.Time{}
	current.recent = cache.recent.PushFront(current)
	cache.bytes += len(result.Data)
}

// removeData 移除缓存数据，保留还在执行的读取。
func (cache *Cache) removeData(current *query) {
	if current.recent == nil {
		return
	}
	cache.recent.Remove(current.recent)
	cache.bytes -= len(current.data)
	current.recent = nil
	current.data = nil
}

// prune 清理无缓存且无活动请求的记录，旧请求不能删除新记录。
func (cache *Cache) prune(current *query) {
	if current.users == 0 && !current.background && current.recent == nil && cache.queries[current.key] == current {
		delete(cache.queries, current.key)
	}
}

// release 结束一次读取或等待，在最后一个使用方离开时回收空记录。
func (cache *Cache) release(current *query) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	current.users--
	cache.prune(current)
}

// discard 断开旧查询供后续读取开始新请求，保留旧记录供等待者发现失效。
func (cache *Cache) discard(current *query) {
	current.invalidated = true
	cache.removeData(current)
	delete(cache.queries, current.key)
}
