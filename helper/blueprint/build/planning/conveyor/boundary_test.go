package conveyor

// 文件职责：验证联合接口分配。使用：运行规划包单元测试。边界：只核对次序、最小间隔和切向，不代替实际带段核验。

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// TestConveyorBoundaryJointRows 职责：确认有向接头可避开错误奇偶行并保持调用顺序。
// 使用：同时放置输入与输出。边界：一组多来源只占一行，所有成员仍参与投影。
func TestConveyorBoundaryJointRows(t *testing.T) {
	requests := []BoundaryRequest{
		{Heads: []Port{{Y: 5, DY: 1}}},
		{Output: true, Heads: []Port{{Y: 1, DX: -1}, {Y: 1, DX: -1}}},
		{Heads: []Port{{Y: 4, DY: -1}}},
	}
	got, err := BoundaryRows(t.Context(), requests, 0, 6, 2, .3)
	if err != nil || !slices.Equal(got, []int{6, 1, 3}) {
		t.Fatalf("落位 %v，错误 %v", got, err)
	}
}

// TestConveyorBoundaryConstraints 职责：确认混合方向地面口仍需隔离。使用：高度临界、密集等候和取消请求。边界：无解不得返回部分位置。
func TestConveyorBoundaryConstraints(t *testing.T) {
	req := []BoundaryRequest{{Heads: []Port{{Y: 1}}}, {Output: true, Heads: []Port{{Y: 1}}}}
	if rows, err := BoundaryRows(t.Context(), req, 0, 1, 1, .3); err != nil || rows != nil {
		t.Fatalf("相邻反向口不应同时落地 %v %v", rows, err)
	}
	if rows, err := BoundaryRows(t.Context(), req, 0, 2, 1, .3); err != nil || !slices.Equal(rows, []int{0, 2}) {
		t.Fatalf("两格反向口应可落地 %v %v", rows, err)
	}
	req[1].Output = false
	if rows, err := BoundaryRows(t.Context(), req, 0, 1, 1, .3); err != nil || !slices.Equal(rows, []int{0, 1}) {
		t.Fatalf("同向邻格应可落地 %v %v", rows, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if rows, err := BoundaryRows(ctx, req, 0, 1, 1, .3); rows != nil || !errors.Is(err, context.Canceled) {
		t.Fatal("取消时不应返回部分位置")
	}
}

// TestConveyorBoundaryProjectsToLegalRow 职责：验证同高带沿切向的正交转角。使用：半格及不足净距的端口。
// 边界：竖直边留足净距，横坐标有无小数不应改变接入行。
func TestConveyorBoundaryProjectsToLegalRow(t *testing.T) {
	for _, tt := range []struct {
		x, y, dy, want float64
		ok             bool
	}{
		{4.5, 4.5, -1, 4, true}, {4.5, 4.25, -1, 0, false}, {4.5, 4.5, 1, 5, true}, {4, 4.5, 1, 5, true}, {8.75, -3.5, -1, -4, true}, {8, -3.5, 1, -3, true}, {4.1, 4.1, -1, 0, false},
	} {
		actual, ok := boundaryApproach(Port{X: tt.x, Y: tt.y, DY: tt.dy}, .28)
		if ok != tt.ok || ok && actual != tt.want {
			t.Fatalf("接入口 %v 的预测为 %g，%v", tt, actual, ok)
		}
	}
}

// TestConveyorBoundaryBreaksOnlyGeometricTies 职责：连续切向先定顺序及原走廊成本，等价时再选最近合法转折行。
// 使用：半格向下接入和两个竞争接头。边界：合法整行不得反过来交换连续目标的先后顺序。
func TestConveyorBoundaryBreaksOnlyGeometricTies(t *testing.T) {
	ctx := t.Context()
	request := []BoundaryRequest{{Heads: []Port{{X: 6.5, Y: 4.5, DY: -1}}}}
	if rows, err := BoundaryRows(ctx, request, 0, 7, 1, .28); err != nil || !slices.Equal(rows, []int{4}) {
		t.Fatalf("半格转折应选近侧合法行，实际 %v，错误 %v", rows, err)
	}
	request[0].Output = true
	if rows, err := BoundaryRows(ctx, request, 0, 7, 1, .28); err != nil || !slices.Equal(rows, []int{3}) {
		t.Fatalf("出货不应套用入口的接驳模型，实际 %v，错误 %v", rows, err)
	}
	request[0].Output = false
	request[0].Heads[0].Z = 1
	if rows, err := BoundaryRows(ctx, request, 0, 7, 1, .28); err != nil || !slices.Equal(rows, []int{3}) {
		t.Fatalf("高架端口不应套用地面接入距离，实际 %v，错误 %v", rows, err)
	}
	ordered := []BoundaryRequest{
		{Heads: []Port{{Y: 1.5, DY: -1}}}, {Heads: []Port{{Y: .75, DX: -1}}},
	}
	if rows, err := BoundaryRows(ctx, ordered, 0, 1, 1, .28); err != nil || !slices.Equal(rows, []int{0, 1}) {
		t.Fatalf("整行投影不应交换物料顺序，实际 %v，错误 %v", rows, err)
	}
}

// TestConveyorBoundaryMinimumSeparation 职责：用穷举法核验整数行分配在混合方向和最小间隔下的最优性。
// 使用：固定三口连续投影顺序，逐一改变用途、可用高度和同向间隔。边界：按原顺序比较，等价解不强制固定排列。
func TestConveyorBoundaryMinimumSeparation(t *testing.T) {
	for mask := range 8 {
		request := []BoundaryRequest{
			{Output: mask&1 != 0, Heads: []Port{{X: 3.5, Y: 1.5, DY: -1}}},
			{Output: mask&2 != 0, Heads: []Port{{X: 3, Y: 1, DX: -1}}},
			{Output: mask&4 != 0, Heads: []Port{{X: 3.5, Y: 1.5, DY: 1}}},
		}
		for pitch := 1; pitch <= 2; pitch++ {
			for top := 1; top <= 6; top++ {
				gap := func(i int) int {
					if request[i].Output != request[i+1].Output {
						return 2
					}
					return pitch
				}
				cost := func(a, b, c int) float64 {
					return boundaryOffset(request[0].Heads[0], float64(a)) +
						boundaryOffset(request[1].Heads[0], float64(b)) +
						boundaryOffset(request[2].Heads[0], float64(c))
				}
				best := -1.
				for a := -1; a <= top; a++ {
					for b := a + gap(0); b <= top; b++ {
						for c := b + gap(1); c <= top; c++ {
							v := cost(a, b, c)
							if best < 0 || v < best {
								best = v
							}
						}
					}
				}
				rows, e := BoundaryRows(t.Context(), request, -1, top, pitch, .28)
				valid := len(rows) == 3 && rows[0] >= -1 && rows[2] <= top &&
					rows[1]-rows[0] >= gap(0) && rows[2]-rows[1] >= gap(1) &&
					cost(rows[0], rows[1], rows[2]) == best
				if e != nil || best < 0 && rows != nil || best >= 0 && !valid {
					t.Fatalf("方向 %03b，间隔 %d，上界 %d，最优代价 %g，结果 %v，错误 %v", mask, pitch, top, best, rows, e)
				}
			}
		}
	}
}
