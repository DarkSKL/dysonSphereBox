package harness

// 文件职责：隔离可选挂载和上下文钩子故障。使用：宿主按代次选择与观察。
// 边界：超时丢弃，取消域不能赋予工具调用权。

import (
	"context"
	"errors"
	"sync"
	"time"
)

// memoryName 职责：保留本地记忆入口；使用：注册检查；边界：原名和别名同等受限。
func memoryName(name string) bool {
	return name == "context_search" || name == "context_read" || name == "context_manage"
}

// safeMount 职责：捕获插件挂载异常；使用：启动和热启；边界：核心故障仍返回错误。
func safeMount(ctx context.Context, p Plugin, r *Runtime) (err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("插件挂载异常")
		}
	}()
	return p.Mount(ctx, r)
}

// safeUnmount 职责：隔离卸载异常；使用：关闭和失败回滚；边界：调用前已撤权。
func safeUnmount(p Plugin) (err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("插件卸载异常")
		}
	}()
	return p.Unmount(context.Background())
}

// MountFailed 职责：识别显式可选挂载故障；使用：冷启动隔离；边界：冲突和策略错误不吞掉。
func (r *Runtime) MountFailed(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.plugins[id] != nil && r.plugins[id].failed
}

// contextHooks 职责：取得唯一可见选择器；使用：每轮取快照；边界：版本不符拒绝。
func (r *Runtime) contextHooks(session string, version uint64) *HookPipeline {
	s := r.current.Load()
	if s.version != version || s.policy.Blocked || r.ctx.Err() != nil {
		return nil
	}
	for id, h := range s.hooks {
		if h.SelectContext != nil && s.visible(id, session) && enabled(s.switches.Plugins, id) {
			return h
		}
	}
	return nil
}

// HasSelector 职责：检查增强可用性；使用：准备前；边界：不可见时不生成投影。
func (r *Runtime) HasSelector(session string, version uint64) bool {
	return r.contextHooks(session, version) != nil
}

// SelectPlan 职责：每会话最多一个选择任务；使用：请求准备阶段；边界：超时任务在实际退出前仍占槽。
func (r *Runtime) SelectPlan(ctx context.Context, in ContextInput) (ContextPlan, error) {
	invalid := errors.New("无有效上下文建议")
	h := r.contextHooks(in.Scope.SessionID, in.Revision.Registry)
	if h == nil || ctx.Err() != nil {
		return ContextPlan{}, invalid
	}
	if _, busy := r.selecting.LoadOrStore(in.Scope.SessionID, true); busy {
		return ContextPlan{}, invalid
	}
	wait, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	ch := make(chan ContextPlan, 1)
	go func() {
		defer r.selecting.Delete(in.Scope.SessionID)
		defer func() { recover(); close(ch) }()
		plan, err := h.SelectContext(wait, in)
		if err == nil && wait.Err() == nil {
			ch <- plan
		}
	}()
	select {
	case <-wait.Done():
		return ContextPlan{}, wait.Err()
	case plan, ok := <-ch:
		if !ok || wait.Err() != nil || r.ContextEpoch() != in.Revision.Mount || r.contextHooks(in.Scope.SessionID, in.Revision.Registry) != h {
			return ContextPlan{}, invalid
		}
		return plan, nil
	}
}

// ValidReferences 职责：复核插件私有引用；使用：发送前；边界：超时或异常拒绝。
func (r *Runtime) ValidReferences(ctx context.Context, scope ContextScope, rev ContextRevision, refs []string) bool {
	h := r.contextHooks(scope.SessionID, rev.Registry)
	if h == nil || h.ValidateReference == nil {
		return false
	}
	if _, busy := r.checking.LoadOrStore(scope.SessionID, true); busy {
		return false
	}
	wait, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	done := make(chan bool, 1)
	go func() {
		defer r.checking.Delete(scope.SessionID)
		defer func() { recover(); close(done) }()
		for _, ref := range refs {
			if wait.Err() != nil || !h.ValidateReference(wait, scope, rev, ref) {
				return
			}
		}
		done <- true
	}()
	select {
	case <-wait.Done():
		return false
	case ok := <-done:
		return ok && wait.Err() == nil && r.Version() == rev.Registry && r.ContextEpoch() == rev.Mount
	}
}

// batchQueue 职责：有界串行投递；使用：首次订阅时创建；边界：满队列不阻塞前台。
type batchQueue struct {
	once    sync.Once
	pending chan ContextBatch
}

// ObserveSettled 职责：投递已落账事件；使用：前台安全边界；边界：版本变化和关闭后丢弃。
func (r *Runtime) ObserveSettled(b ContextBatch) bool {
	if r.ContextEpoch() != b.Revision.Mount || r.Version() != b.Revision.Registry || r.ctx.Err() != nil {
		return false
	}
	q := &r.batches
	q.once.Do(func() { q.pending = make(chan ContextBatch, 64); go r.observeLoop(q.pending) })
	select {
	case q.pending <- b:
		return true
	default:
		return false
	}
}

// observeLoop 职责：隔离观察者；使用：内核运行期；边界：不回写原回执。
func (r *Runtime) observeLoop(queue <-chan ContextBatch) {
	for {
		select {
		case <-r.ctx.Done():
			return
		case b := <-queue:
			s := r.current.Load()
			for id, h := range s.hooks {
				if r.ContextEpoch() != b.Revision.Mount || h.ObserveBatch == nil || !enabled(s.switches.Plugins, id) || !s.visible(id, b.Scope.SessionID) || s.version != b.Revision.Registry || r.current.Load() != s {
					continue
				}
				copyBatch := b
				copyBatch.Results = append([]ContextResult(nil), b.Results...)
				func() { defer func() { recover() }(); h.ObserveBatch(r.ctx, copyBatch) }()
			}
		}
	}
}
