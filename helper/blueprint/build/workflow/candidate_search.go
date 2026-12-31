package workflow

// 文件职责：在受限预算下搜索候选并确定获选工作区。使用：候选节点完成输入绑定后调用。边界：取消和致命错误须等并发任务退出，再归还工作区。

import (
	"context"
	"errors"
	"fmt"
	"math"
	"runtime/debug"
	"sync"
	"time"
)

// searchCandidates 职责：执行一组有界叶候选并交回获选工作区所有权；使用：items 与条件 groups 共用；边界：不执行备用、不发布 selected，也不修改原父工作区。
func (e *executor) searchCandidates(ctx context.Context, n *compiledNode, parent *workspace, bound []map[string]any, path string, cutoff time.Time) (winner *candidateResult, err error) {
	spec := n.ast.Candidates
	quickStation := spec.IncludeCurrent && e.options.FirstVerifiedLayout && spec.Comparator == "station-refinement"
	allowOne := quickStation && len(bound) == 1 && e.options.FirstStationRefinementMS > 0 &&
		(!e.options.UseParentDeadline || e.options.ActiveTimeout != nil)
	if allowOne {
		// AST 在任务间共享，短试装只缩小本次精修时窗，父取消、收尾预留和基线继续生效。
		local := *spec
		if local.TimeoutMs <= 0 || local.TimeoutMs > e.options.FirstStationRefinementMS {
			local.TimeoutMs = e.options.FirstStationRefinementMS
		}
		spec = &local
	}
	if err = e.budget.addCandidates(len(bound)); err != nil {
		return nil, err
	}
	items := bound
	verifiedLayout := e.options.FirstVerifiedLayout && spec.Comparator == "layout" && spec.SettleMs > 0
	first := spec.Selection == "first" || verifiedLayout
	score := e.options.Score
	if n.scorer != "" {
		score = e.options.Scorers[n.scorer]
	}
	var compare Comparator
	if spec.Comparator != "" {
		compare = e.options.Comparators[spec.Comparator]
		if compare == nil {
			return nil, fmt.Errorf("%s: comparator %q is not registered", path, spec.Comparator)
		}
	}
	if !first && compare == nil && score == nil && !(spec.IncludeCurrent && len(bound) == 0 && n.scorer == "") {
		return nil, fmt.Errorf("%s: candidate scorer %q is not registered", path, n.scorer)
	}
	parallel := spec.Parallel
	if parallel == 0 {
		parallel = e.plan.limits.Parallel
	}
	// 请求并发同时限制工作区派发，避免只限工具槽却预留整波大型图。
	parallel = min(parallel, cap(e.budget.semaphore))
	if verifiedLayout {
		parallel = 1
	}
	deadline := e.candidateCutoff(ctx, spec, time.Now())
	if !cutoff.IsZero() && (deadline.IsZero() || cutoff.Before(deadline)) {
		deadline = cutoff
	}
	searchCtx := ctx
	if !deadline.IsZero() {
		if parentDeadline, ok := parentCandidateCutoff(ctx); !ok || deadline.Before(parentDeadline) {
			searchCtx = context.WithValue(ctx, enclosingSearchCutoff{}, deadline)
		}
	}
	groupCtx, cancel := context.WithCancelCause(searchCtx)
	scheduled := 0
	satisfied := false
	defer func() {
		for index := scheduled; index < len(bound); index++ {
			event := e.eventFor(n, parent, fmt.Sprintf("%s/candidate:%06d", path, index), path, "candidate", "skipped")
			event.Candidate = index
			event.Tool = ""
			event.Selection = "not-scheduled"
			if ctx.Err() != nil {
				event.Selection = "parent-canceled"
			} else if groupCtx.Err() != nil {
				event.Selection = "local-search-stopped"
			} else if satisfied {
				event.Selection = "stop-condition-satisfied"
			}
			e.emitExecution(event)
		}
	}()
	defer func() {
		if winner != nil {
			winner.cancel = cancel
		} else {
			cancel(nil)
		}
	}()
	var timer *time.Timer
	if !deadline.IsZero() {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			cancel(localDeadline)
		} else {
			timer = time.AfterFunc(remaining, func() { cancel(localDeadline) })
			defer timer.Stop()
		}
	}
	var stopSettling context.CancelFunc
	startSettling := sync.OnceFunc(func() { stopSettling = e.startCandidateSettle(groupCtx, spec, cancel) })
	defer func() {
		if stopSettling != nil {
			stopSettling()
		}
	}()
	var fatalMu sync.Mutex
	var fatal error
	fatalError := func(failure error) {
		if failure == nil {
			return
		}
		fatalMu.Lock()
		if fatal == nil {
			fatal = failure
		}
		fatalMu.Unlock()
		cancel(failure)
	}
	var best *candidateResult
	stopCondition := e.options.StopConditions[spec.StopWhen]
	if spec.StopWhen != "" && stopCondition == nil {
		return nil, fmt.Errorf("%s: stop condition %q is not registered", path, spec.StopWhen)
	}
	var reference *FrozenSnapshot
	defer func() {
		if winner != best {
			e.releaseResult(best)
		}
	}()
	if spec.IncludeCurrent {
		best, err = e.currentCandidate(ctx, parent, score, compare)
		if err != nil {
			return nil, err
		}
		best.context = groupCtx
		reference = best.snapshot
		if quickStation && !allowOne {
			return best, nil
		}
		startSettling()
	}
	var failures []error
	stop := false
	localStopped := false
	for start := 0; start < len(items) && !stop; start += parallel {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if groupCtx.Err() != nil {
			localStopped = true
			break
		}
		end := start + parallel
		if end > len(items) {
			end = len(items)
		}
		wave := make([]candidateResult, end-start)
		scheduled = end
		var wait sync.WaitGroup
		for index := start; index < end; index++ {
			offset := index - start
			wave[offset].index = index
			wait.Add(1)
			go func(index, offset int) {
				defer wait.Done()
				r := &wave[offset]
				candidatePath := fmt.Sprintf("%s/candidate:%06d", path, index)
				r.path = candidatePath
				r.context = groupCtx
				candidateStarted := time.Now()
				defer func() {
					if x := recover(); x != nil {
						r.err = &ExecutionError{Node: candidatePath, Cause: fmt.Errorf("candidate panic: %v", x), Stack: string(debug.Stack())}
					}
					if r.err != nil {
						if !recoverable(r.err) && !((errors.Is(r.err, context.Canceled) || errors.Is(r.err, context.DeadlineExceeded)) && groupCtx.Err() != nil) {
							fatalError(r.err)
						}
						if x := e.observeCandidate(n, parent, CandidateEvent{Kind: "rejected", Path: candidatePath, Ordinal: index, Context: groupCtx, Failure: r.err}, candidateStarted); x != nil {
							fatalError(x)
						}
					}
				}()
				if r.err = groupCtx.Err(); r.err != nil {
					return
				}
				if r.err = e.observeCandidate(n, parent, CandidateEvent{Kind: "started", Path: candidatePath, Ordinal: index, Context: groupCtx}, time.Time{}); r.err != nil {
					return
				}
				r.work, r.err = e.candidateWork(parent, index)
				if r.err != nil {
					return
				}
				r.work.scope = candidatePath
				r.err = e.flow(groupCtx, n.children, r.work, bound[index], candidatePath)
				if r.err != nil {
					return
				}
				// 工作区与比较快照共同存活；封闭图已经由工作区计量，只有可变克隆和容器新增空间。
				r.work.instance.mu.Lock()
				extra, sizeErr := stateCloneSize(r.work.instance.slots)
				r.work.instance.mu.Unlock()
				if sizeErr != nil {
					r.err = sizeErr
					return
				}
				if r.err = e.budget.resize(extra); r.err != nil {
					return
				}
				r.snapshotBytes = extra
				r.snapshot, r.err = r.work.instance.freezeFor(r.work.region)
				if r.err != nil {
					return
				}
				if !first && compare == nil {
					r.score, r.err = score(r.snapshot)
					if r.err != nil {
						return
					}
					r.score = append([]float64(nil), r.score...)
					for _, v := range r.score {
						if math.IsNaN(v) || math.IsInf(v, 0) {
							r.err = fmt.Errorf("nonfinite candidate score")
							return
						}
					}
				}
				if r.err = e.observeCandidate(n, parent, CandidateEvent{Kind: "succeeded", Path: candidatePath, Ordinal: index, Context: groupCtx, Snapshot: r.snapshot}, candidateStarted); r.err != nil {
					return
				}
				startSettling()
			}(index, offset)
		}
		wait.Wait()
		fatalMu.Lock()
		waveFatal := fatal
		fatalMu.Unlock()
		if ctx.Err() != nil {
			waveFatal = ctx.Err()
		}
		if waveFatal != nil {
			for j := range wave {
				e.releaseResult(&wave[j])
			}
			return nil, waveFatal
		}
		if groupCtx.Err() != nil {
			cause := context.Cause(groupCtx)
			if cause != localDeadline && cause != localSettle {
				for j := range wave {
					e.releaseResult(&wave[j])
				}
				return nil, cause
			}
			localStopped = true
		}
		for j := range wave {
			r := &wave[j]
			if r.err != nil {
				if recoverable(r.err) {
					failures = append(failures, r.err)
					if first && len(spec.AdvanceOn) > 0 && !matchesApprovedFailure(r.err, spec.AdvanceOn) {
						stop = true
					}
				}
				e.releaseResult(r)
				continue
			}
			if stop {
				e.releaseResult(r)
				continue
			}
			choose := best == nil
			if best != nil && !first {
				var x error
				choose, x = e.preferCandidate(n, r, best)
				if x != nil {
					for k := j; k < len(wave); k++ {
						e.releaseResult(&wave[k])
					}
					return nil, x
				}
			}
			if choose {
				e.releaseResult(best)
				best = r
			} else {
				e.releaseResult(r)
			}
			if first {
				stop = true
			}
		}
		if stopCondition != nil && best != nil && !best.baseline && !localStopped {
			stop, err = stopCondition(best.snapshot, reference)
			if err != nil {
				return nil, err
			}
			satisfied = stop
		}
		if localStopped {
			break
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if best == nil {
		if localStopped {
			if spec.TimeoutFailure == "" {
				return nil, &ExecutionError{Node: path, Cause: errors.Join(context.DeadlineExceeded, localDeadline)}
			}
			failures = append(failures, &Failure{Code: spec.TimeoutFailure, Message: "local optimization deadline", Cause: localDeadline, synthetic: true})
		}
		return nil, noCandidateError(path, failures)
	}
	if !best.baseline {
		best.path = fmt.Sprintf("%s/candidate:%06d", path, best.index)
	}
	best.context = groupCtx
	best.failures = errors.Join(failures...)
	best.stopped = localStopped
	return best, nil
}
