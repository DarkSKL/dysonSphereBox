package workflow

// 文件职责：核对局部择优和父任务取消的交接；使用：候选调度回归；边界：使用真实工作空间冻结与评分，不依赖图纸规模或机器速度。

import (
	"context"
	"errors"
	"testing"
	"time"
)

// deadlineFixture 职责：构造隔离的最小候选组；使用：局部超时与任务取消对照；边界：空状态不包含任何可跨组共享的业务数据。
func deadlineFixture(t *testing.T) (*executor, *compiledNode, *workspace) {
	t.Helper()
	instance, err := NewInstance(nil)
	if err != nil {
		t.Fatal(err)
	}
	// 候选没有写步骤，继承已验证的空基线；只测试调度是否保留该版本，不为实际业务对象授予编码权。
	instance.validated, instance.hasValidation = instance.revision, true
	limits := Limits{Parallel: 2, Candidates: 4, Steps: 16, StateBytes: 1 << 20}
	e := &executor{plan: &Plan{limits: limits}, budget: &budget{limits: limits, semaphore: make(chan struct{}, 2)}}
	e.options.Score = func(*FrozenSnapshot) ([]float64, error) { return []float64{1}, nil }
	n := &compiledNode{ast: Node{Candidates: &Candidates{Selection: "best", Parallel: 2, SettleMs: 10}}}
	return e, n, &workspace{instance: instance}
}

// TestSettleRetainsCompleteCandidate 职责：同组另一候选超时后仍交付已冻结胜者；使用：首个成功触发优化宽限；边界：父任务取消优先，未完成的候选不得替代已验收候选。
func TestSettleRetainsCompleteCandidate(t *testing.T) {
	for _, cancelParent := range []bool{false, true} {
		e, n, parent := deadlineFixture(t)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		e.options.Observe = func(ev CandidateEvent) error {
			if ev.Kind == "succeeded" && ev.Ordinal == 0 && cancelParent {
				cancel()
			}
			if ev.Kind == "started" && ev.Ordinal == 1 {
				<-ev.Context.Done()
				return ev.Context.Err()
			}
			return nil
		}
		winner, err := e.searchCandidates(ctx, n, parent, []map[string]any{{}, {}}, "test", time.Time{})
		cancel()
		if cancelParent {
			if winner != nil || !errors.Is(err, context.Canceled) {
				t.Fatalf("父任务取消仍有结果或错误不符 %v", err)
			}
		} else {
			if err != nil || winner == nil || winner.index != 0 || winner.snapshot == nil || !winner.snapshot.Validated() || !winner.stopped {
				t.Fatalf("完整胜者没有保留 %v", err)
			}
			e.releaseResult(winner)
		}
	}
}

// TestDeadlineWithoutCandidate 职责：没有完整候选时保留截止标记；使用：上层公开错误分类；边界：明确截止不能当作物理无解。
func TestDeadlineWithoutCandidate(t *testing.T) {
	e, n, parent := deadlineFixture(t)
	winner, err := e.searchCandidates(t.Context(), n, parent, []map[string]any{{}}, "test", time.Now().Add(-time.Second))
	if winner != nil || !IsCandidateDeadline(err) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("缺少局部截止原因 %v", err)
	}
}
