package build

// 文件职责：锁定端点和电塔搜索的实际预算、取消传播与失败回滚。
// 使用：原版和简化版同一测试文件。边界：合成的互斥域只触发真实求解器，不改生产预算和碰撞容差。

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/placement"
)

// TestNativeBudgetAndCancellation 职责：核对等价几何压缩后的可行顺序和两万次赋值上限。
// 使用：八种互斥位置依次容纳八根和九根臂。边界：失败不可发布部分端点，取消和过期明确交回调用者。
func TestNativeBudgetAndCancellation(t *testing.T) {
	records := make([]blueprint.Building, 9)
	domains := make([]nativeInserterDomain, len(records))
	for i := range domains {
		domains[i].index = i
		records[i].Index = int32(i)
		for slot := 0; slot < 8; slot++ {
			box := placement.Box{Center: placement.Vector{float64(slot), 0, 0}, HalfSize: placement.Vector{.25, .25, .25}, Axes: [3]placement.Vector{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}}
			domains[i].choices = append(domains[i].choices, nativeInserterChoice{boxes: []placement.OwnedBox{{Owner: i, Geometry: box}}})
		}
	}
	if got, err := solveNativeInserterDomains(t.Context(), records[:8], domains[:8]); err != nil || !reflect.DeepEqual(got, []int{0, 1, 2, 3, 4, 5, 6, 7}) {
		t.Fatalf("优先顺序变化 %v %v", got, err)
	}
	got, err := solveNativeInserterDomains(t.Context(), records, domains)
	var failure *blueprint.Error
	if got != nil || !errors.As(err, &failure) || failure.Code != "GEN_E_COLLISION" || !strings.Contains(failure.Message, "在20000次赋值内") {
		t.Fatalf("端点预算或错误变化 %v %v", got, err)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	expired, stop := context.WithDeadline(t.Context(), time.Unix(0, 0))
	defer stop()
	for _, ctx := range []context.Context{cancelled, expired} {
		got, err := solveNativeInserterDomains(ctx, records, domains)
		if got != nil || err != ctx.Err() {
			t.Fatalf("端点取消传播变化 %v %v", got, err)
		}
	}
}

// TestUnitPowerBudgetAndRollback 职责：核对电塔评分上限、递归节点上限和失败回滚。
// 使用：两处等分塔位均可覆盖全部消费者，立即完成也必须计入搜索预算。边界：评分未完成和取消均不得发布塔位。
func TestUnitPowerBudgetAndRollback(t *testing.T) {
	makeSolver := func(ctx context.Context, nodes, prior int) *connectedPowerSolver {
		policy := DefaultLayoutSearchPolicy()
		policy.PowerSearchNodes, policy.PowerSearchBranches = nodes, 1
		b := &builder{generationCtx: ctx, policy: &assemblyPolicy{search: &policy}}
		s := &connectedPowerSolver{index: &connectedPowerIndex{builder: b, ctx: ctx}, evaluations: prior, coverEpoch: make([]int, 2)}
		for i := 0; i < 2; i++ {
			s.domains = append(s.domains, connectedPowerDomain{remaining: 2, values: []int{1, 0}})
			s.choices = append(s.choices, connectedPowerChoice{domains: []int{0, 1}, prepared: true, conflicts: []int{i}})
		}
		return s
	}
	s := makeSolver(t.Context(), 2, 499998)
	if ok, err := s.search(); !ok || err != nil || s.nodes != 2 || s.evaluations != 500000 || !reflect.DeepEqual(s.selected, []int{1}) {
		t.Fatalf("预算边界或等分选择变化 %v %v %v", ok, err, s.selected)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	expired, stop := context.WithDeadline(t.Context(), time.Unix(0, 0))
	defer stop()
	for _, test := range []struct {
		ctx          context.Context
		nodes, prior int
		code, detail string
	}{
		{t.Context(), 1, 0, "GEN_E_POWER_COVERAGE", "达到 1 个节点"},
		{t.Context(), 2, 499999, "GEN_E_POWER_COVERAGE", "达到500000次"},
		{cancelled, 2, 0, "GEN_E_TIMEOUT", "直连约束前向搜索"},
		{expired, 2, 0, "GEN_E_TIMEOUT", "直连约束前向搜索"},
	} {
		s := makeSolver(test.ctx, test.nodes, test.prior)
		ok, err := s.search()
		var failure *blueprint.Error
		if ok || len(s.selected) > 0 || !errors.As(err, &failure) || failure.Code != test.code || !strings.Contains(failure.Message, test.detail) {
			t.Fatalf("供电错误或部分提交 %v %v", s.selected, err)
		}
		for i, d := range s.domains {
			if d.covered != 0 || d.remaining != 2 || s.choices[i].blocked != 0 {
				t.Fatalf("失败后第 %d 个计数未恢复", i)
			}
		}
	}
}
