package workflow

// 文件职责：调度嵌套有界候选、局部优化截止和确定性归约；使用：引擎候选节点；边界：只有声明无解允许推进，父取消及致命失败必须取消并等待整波。

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"time"
)

// candidateResult 职责：保存一次隔离尝试；使用：按输入序号归约；边界：不拼接不同候选的状态。
type candidateResult struct {
	work          *workspace
	snapshot      *FrozenSnapshot
	score         []float64
	err           error
	index         int
	snapshotBytes int64
	path          string
	context       context.Context
	failures      error
	stopped       bool
	baseline      bool
	cancel        context.CancelCauseFunc
}

// localDeadline 职责：标记本组显式截止；使用：允许保留完整 winner；边界：与父任务取消区分。
var localDeadline = errors.New("candidate local optimization deadline")

// localSettle 职责：标记成功后的优化宽限结束；使用：允许保留完整 winner；边界：不属于领域算法失败。
var localSettle = errors.New("candidate settle period elapsed")

// release 职责：归还候选状态预算；使用：淘汰或采用后；边界：每个工作区仅释放一次。
func (e *executor) release(w *workspace) {
	if w != nil {
		_ = e.budget.resize(-w.retained)
		w.retained = 0
		w.instance = nil
		w.inherited = nil
	}
}

// releaseResult 职责：释放候选及其比较快照；使用：确定性归约；边界：冻结快照由内核拥有，观察者保留时自行负责外部内存。
func (e *executor) releaseResult(r *candidateResult) {
	if r == nil {
		return
	}
	if r.cancel != nil {
		r.cancel(nil)
		r.cancel = nil
	}
	e.release(r.work)
	if r.snapshotBytes > 0 {
		_ = e.budget.resize(-r.snapshotBytes)
		r.snapshotBytes = 0
	}
	r.snapshot = nil
	r.work = nil
	r.score = nil
}

// candidateWork 职责：预留容器预算后分叉；使用：调度波次；边界：父工作区在全部子候选结算前保留其槽位预算。
func (e *executor) candidateWork(parent *workspace, index int) (*workspace, error) {
	parent.instance.mu.Lock()
	size := stateContainerSize(parent.instance.slots)
	parent.instance.mu.Unlock()
	if err := e.budget.resize(size); err != nil {
		return nil, err
	}
	instance := parent.instance.clone()
	return &workspace{instance: instance, region: parent.region, candidate: index, retained: size, inherited: instance.slots}, nil
}

// better 职责：比较有限有序指标；使用：按输入顺序归约；边界：完全相同保留较早输入。
func better(a, b []float64) bool {
	for j := range a {
		if a[j] < b[j] {
			return true
		}
		if a[j] > b[j] {
			return false
		}
	}
	return false
}

// recoverable 职责：识别调用器确认的无解；使用：候选回退；边界：取消、panic、预算和未知错误不能推进。
func recoverable(err error) bool { var x *ExecutionError; return errors.As(err, &x) && x.Recoverable }

// observe 职责：发送调度生命周期；使用：外部预览适配；边界：回调不能获得主实例或调度设施。
func (e *executor) observe(event CandidateEvent) (err error) {
	defer func() {
		if x := recover(); x != nil {
			err = &ExecutionError{Node: event.Path, Cause: fmt.Errorf("candidate observer panic: %v", x), Stack: string(debug.Stack())}
		}
	}()
	if e.options.Observe == nil {
		return nil
	}
	return e.options.Observe(event)
}

// candidates 职责：冻结候选列表或条件组并采用完整结果；使用：编译节点；边界：所有叶调度复用同一执行器，工具不能自行遍历候选。
func (e *executor) candidates(ctx context.Context, n *compiledNode, parent *workspace, inputs map[string]any, path string) error {
	if n.ast.Candidates.IncludeCurrent {
		parent.instance.mu.Lock()
		valid := parent.region == "" && parent.instance.validationValid("")
		parent.instance.mu.Unlock()
		if !valid {
			return fmt.Errorf("%s: includeCurrent parent is not fully validated", path)
		}
	}
	if n.groups != nil {
		return e.candidateGroups(ctx, n, parent, inputs, path)
	}
	values, err := resolve(ctx, e.plan.registry, n.items, inputs, parent.instance, parent.region, parent.candidate, path, nil)
	if err != nil {
		return err
	}
	bound, err := bindCandidateItems(values, n.inputs)
	if err != nil {
		return err
	}
	if len(bound) == 0 && !n.ast.Candidates.IncludeCurrent {
		return fmt.Errorf("%s: candidate items must be nonempty array", path)
	}
	best, err := e.searchCandidates(ctx, n, parent, bound, path, time.Time{})
	if err != nil {
		return e.candidateFallback(ctx, n, parent, inputs, path, err)
	}
	defer e.releaseResult(best)
	return e.adoptCandidate(ctx, n, parent, best)
}
