package workflow

// 文件职责：统一计算候选优化的绝对局部截止；使用：普通列表与条件组；边界：只缩短优化窗口，不设置新的任务总截止。

import (
	"context"
	"time"
)

// enclosingSearchCutoff 记录上层候选比较的结束时间，供子候选为归约和终检预留时间。
// 调用方取消和任务硬截止仍由原 context 传播。
type enclosingSearchCutoff struct{}

func parentCandidateCutoff(ctx context.Context) (time.Time, bool) {
	hard, ok := ctx.Deadline()
	if local, exists := ctx.Value(enclosingSearchCutoff{}).(time.Time); exists && (!ok || local.Before(hard)) {
		return local, true
	}
	return hard, ok
}

// startCandidateSettle 在已有完整候选后启动选优时窗。可恢复规划只计有效计算，首个合规解仍沿用父搜索。
func (e *executor) startCandidateSettle(ctx context.Context, spec *Candidates, cancel context.CancelCauseFunc) context.CancelFunc {
	ms, cause := spec.SettleMs, localSettle
	if e.options.UseParentDeadline && spec.IncludeCurrent && spec.TimeoutMs > 0 && (ms == 0 || spec.TimeoutMs < ms) {
		// 精修组进入前已有通过终检的基线，精修用尽自己的预算即可交回该结果。
		ms, cause = spec.TimeoutMs, localDeadline
	}
	if ms <= 0 {
		return nil
	}
	window := time.Duration(ms) * time.Millisecond
	if !e.options.UseParentDeadline {
		timer := time.AfterFunc(window, func() { cancel(cause) })
		return func() { timer.Stop() }
	}
	if e.options.ActiveTimeout == nil {
		return nil
	}
	timed, release := e.options.ActiveTimeout(ctx, window)
	stop := context.AfterFunc(timed, func() {
		if ctx.Err() == nil && context.Cause(timed) == context.DeadlineExceeded {
			cancel(cause)
		}
	})
	return func() {
		stop()
		release()
	}
}

// candidateCutoff 职责：划分单带试摆、邻带搜索和收尾时间；使用：候选组启动时计算；边界：可暂停任务沿用父控制器，普通工作台沿用配置时限。
func (e *executor) candidateCutoff(ctx context.Context, spec *Candidates, started time.Time) time.Time {
	if e.options.UseParentDeadline {
		return time.Time{}
	}
	timeout, reserve := int64(spec.TimeoutMs), int64(spec.ReserveMs)
	parent, hasDeadline := parentCandidateCutoff(ctx)
	if hasDeadline && e.options.FirstVerifiedLayout && spec.Selection == "first" {
		// 可迁星试摆的父时窗可能短于单带时限或收尾预留。给单带三分之一、给收尾八分之一，其余时间可尝试真实邻带。
		if remaining := parent.Sub(started).Milliseconds(); remaining > 0 {
			if timeout >= remaining {
				timeout = max(1, remaining/3)
			}
			if reserve >= remaining {
				reserve = remaining / 8
			}
		}
	}
	// 短时独立试摆的父时窗可能小于工作台的固定收尾预留。仅允许一次的塔精修可以
	// 使用现有时窗的四分之一以内，保留至少八分之一给后处理。父任务即将截止时仍跳过。
	if hasDeadline && e.options.FirstVerifiedLayout && spec.IncludeCurrent && spec.Comparator == "station-refinement" &&
		timeout > 0 && timeout <= int64(e.options.FirstStationRefinementMS) {
		if left := parent.Sub(started).Milliseconds(); reserve >= left && timeout <= left/4 {
			reserve = max(timeout, left/8)
		}
	}
	var cutoff time.Time
	if timeout > 0 {
		cutoff = started.Add(time.Duration(timeout) * time.Millisecond)
	}
	if reserve > 0 && hasDeadline {
		reserved := started
		if reserve <= int64((time.Duration(1<<63-1))/time.Millisecond) {
			reserved = parent.Add(-time.Duration(reserve) * time.Millisecond)
		}
		if cutoff.IsZero() || reserved.Before(cutoff) {
			cutoff = reserved
		}
	}
	return cutoff
}
