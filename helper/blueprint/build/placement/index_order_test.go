package placement

// 文件职责：复核空间桶去重、首个冲突及统计数量。
// 使用：多桶对象、同一所有者、无效和取消按原登记次序交替。边界：宽相位不能改变精确碰撞结果。

import (
	"context"
	"errors"
	"testing"
)

// TestFirstConflictUniquePairs 职责：验证跨桶候选只计一次，首次发现的冲突保持顺序。使用：同建筑多盒与后续两座建筑交叉登记。边界：取消时不发布冲突，无效盒保持错误。
func TestFirstConflictUniquePairs(t *testing.T) {
	shape := func(owner int, x float64) OwnedBox {
		return OwnedBox{Owner: owner, Geometry: Box{Center: Vector{x, 0, 0}, HalfSize: Vector{1, 9, 9}, Axes: [3]Vector{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}}}
	}
	boxes := []OwnedBox{shape(5, 1), shape(5, 1), shape(2, 4), shape(9, 1)}
	left, right, stats, err := FirstConflictWithStatistics(t.Context(), boxes)
	if err != nil || left != 5 || right != 9 || stats.CandidatePairs != 3 || stats.NarrowPhaseChecks != 3 {
		t.Fatalf("首冲突 %d/%d，统计 %+v，错误 %v", left, right, stats, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, s, e := FirstConflictWithStatistics(ctx, boxes); !errors.Is(e, context.Canceled) || s != (ConflictStatistics{}) {
		t.Fatalf("取消后继续检查 %+v %v", s, e)
	}
	boxes[0].Owner = -1
	if _, _, err := FirstConflict(t.Context(), boxes); err == nil {
		t.Fatal("非法建筑编号未拒绝")
	}
}
