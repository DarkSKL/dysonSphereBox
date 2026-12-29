package workflow

// 文件职责：在真实候选执行器上检验按已验收结果减少无效救援。
// 使用：空组、验证通过、重复比较和取消。边界：不改变原有按失败类型触发的依赖。

import (
	"context"
	"errors"
	"testing"
)

// TestRescueRequiresMissingSolution 职责：核实只在本节点已有有效结果时省下救援组。
// 使用：记录每个组的搜索状态和跳过理由。边界：空组不能充当成功，也不能触发依赖真实失败的组。
func TestRescueRequiresMissingSolution(t *testing.T) {
	for _, prior := range []bool{false, true} {
		e, n, parent := deadlineFixture(t)
		n.ast.Candidates.SettleMs = 0
		groups := []CandidateGroup{
			{ID: "first", Items: []map[string]any{}},
			{ID: "rescue", OnlyIfUnsolved: true, Items: []map[string]any{{}}},
			{ID: "conditional", AfterNoSuccess: []string{"first"}, Items: []map[string]any{{}}},
			{ID: "compare", Items: []map[string]any{{}}},
		}
		if prior {
			groups[0].Items = append(groups[0].Items, map[string]any{})
		}
		n.groups = groups
		if err := e.candidateGroups(t.Context(), n, parent, nil, "stages"); err != nil {
			t.Fatal(err)
		}
		if len(e.groups) != len(groups) {
			t.Fatalf("缺失组轨迹 %v", e.groups)
		}
		first, rescue, conditional, compare := e.groups[0], e.groups[1], e.groups[2], e.groups[3]
		if first.HasSuccess != prior || rescue.HasSuccess == prior || prior && (rescue.Status != "skipped" || rescue.Reason != "earlier-solution") ||
			!prior && first.Status != "empty" || conditional.Status != "skipped" || conditional.Reason != "no-triggering-failure" || !compare.HasSuccess {
			t.Fatalf("救援影响了其他比较或误把空组当作成功 %v", e.groups)
		}
	}
}

// TestRescueParentCancellation 职责：当父任务已取消时不试图从救援调度获取成功。
// 使用：取消后仍有待评估的真实候选。边界：调度不得把父任务取消解释成无解。
func TestRescueParentCancellation(t *testing.T) {
	e, n, parent := deadlineFixture(t)
	n.groups = []CandidateGroup{{ID: "fallback", OnlyIfUnsolved: true, Items: []map[string]any{{}}}}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := e.candidateGroups(ctx, n, parent, nil, "canceled"); !errors.Is(err, context.Canceled) {
		t.Fatalf("未传播取消 %v", err)
	}
}
