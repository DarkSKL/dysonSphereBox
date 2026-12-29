package generator

// 文件职责：核对候选预算耗尽对外公开的错误类别；使用：错误投影回归；边界：真实物理失败必须保留，父任务取消具有优先级。

import (
	"DysonSphereBox/helper/blueprint"
	"context"
	"errors"
	"fmt"
	"testing"
)

// TestNestedCandidateDeadline 职责：区分嵌套预算、物理失败和父任务取消；使用：候选失败聚合后的公开出口；边界：未知工作流错误仍按原类别返回。
func TestNestedCandidateDeadline(t *testing.T) {
	layout := &blueprint.Error{Code: "GEN_E_LAYOUT", Message: "布局失败"}
	expired := fmt.Errorf("候选子节点 %w", context.DeadlineExceeded)
	joined := errors.Join(layout, expired)
	for _, tc := range []struct {
		err  error
		want string
	}{{expired, "GEN_E_TIMEOUT"}, {joined, "GEN_E_TIMEOUT"}, {layout, "GEN_E_LAYOUT"}, {errors.New("未知原因"), "GEN_E_WORKFLOW"}} {
		got := publicError(t.Context(), tc.err)
		var domain *blueprint.Error
		if !errors.As(got, &domain) || domain.Code != tc.want || tc.err == joined && !errors.Is(got, layout) {
			t.Fatalf("期望 %s 且保留原因，收到 %v", tc.want, got)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var domain *blueprint.Error
	if !errors.As(publicError(ctx, joined), &domain) || domain.Code != "GEN_E_CANCELED" {
		t.Fatal("父任务取消被局部错误覆盖")
	}
}
