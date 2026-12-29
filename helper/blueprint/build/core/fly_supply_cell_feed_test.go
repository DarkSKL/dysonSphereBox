package build

// 文件职责：验证配送箱局部外供和成品接线的实体拐点。
// 使用：覆盖四个主方向、分数格、异向切线和上下坡。边界：不依赖配方、设备索引或候选排序。

import (
	"math"
	"slices"
	"testing"
)

// TestFlyCellFeedOrthogonal 职责：确保错轴端口之间只走最短正交折线，沿折线连续分配高差。
// 使用：旋转长向与短向偏移、带坡变向及末端需要换轴的接线。边界：保留两个端口与各自整格切线，不要求特定带编号。
func TestFlyCellFeedOrthogonal(t *testing.T) {
	for _, test := range []struct{ delta, into vector }{
		{vector{x: 9, y: 2}, vector{x: 1}},
		{vector{x: 3, y: -4}, vector{x: 1}},
		{vector{x: 5, y: -2, z: 2}, vector{y: 1}},
		{vector{x: 3, y: 4, z: -.5}, vector{y: -1}},
		{vector{x: 7, y: 6, z: 1}, vector{x: -1}},
	} {
		for turn := 0; turn < 4; turn++ {
			start := vector{.25, .75, .5}
			delta := denseRotateVector(test.delta, turn)
			end := vector{start.x + delta.x, start.y + delta.y, start.z + delta.z}
			first, into := denseRotateVector(vector{x: 1}, turn), denseRotateVector(test.into, turn)
			near := vector{start.x + first.x, start.y + first.y, start.z}
			far := vector{end.x - into.x, end.y - into.y, end.z}
			path := sampleFlyCellFeed(start, end, first, into)
			n := len(path)
			if n < 5 || path[0] != start || path[1] != near || path[n-2] != far || path[n-1] != end || !hubStreetRailTurns(path) {
				t.Fatalf("切线丢失或发生反走 %v → %v，路径 %v", start, end, path)
			}
			total := math.Abs(far.x-near.x) + math.Abs(far.y-near.y)
			run, bends := 0., 0
			for i := 1; i < n; i++ {
				a, b := path[i-1], path[i]
				if (a.x == b.x) == (a.y == b.y) || !conveyorGradeOK(a, b) || denseRouteLength(path[i-1:i+1]) > denseRouteMaximumSpan {
					t.Fatalf("斜接、退化、超坡或跨度过长 %v → %v", a, b)
				}
				if i == 1 || i == n-1 {
					continue
				}
				run += math.Abs(b.x-a.x) + math.Abs(b.y-a.y)
				if math.Abs(b.z-(near.z+(far.z-near.z)*run/total)) > 1e-9 {
					t.Fatalf("坡道折点高差不连续 %v", path)
				}
				if i > 2 && (path[i-2].x == a.x) != (a.x == b.x) {
					bends++
				}
			}
			if bends != 1 || math.Abs(run-total) > 1e-9 {
				t.Fatalf("切线之间绕行或多折 %v", path)
			}
		}
	}
}

// TestFlyCellFeedAxisCompatibility 职责：保持原同轴取样并拒绝无法衔接的端口。
// 使用：对照未偏移的平面直送。边界：重叠切线、折返及无坡长不能形成有效路线。
func TestFlyCellFeedAxisCompatibility(t *testing.T) {
	east := vector{x: 1}
	path := sampleFlyCellFeed(vector{}, vector{x: 5}, east, east)
	want := []vector{{}, {x: 1}, {x: 2}, {x: 3}, {x: 4}, {x: 5}}
	if !slices.Equal(path, want) {
		t.Fatalf("同轴直送发生变化 %v", path)
	}
	for _, end := range []vector{{x: 2}, {x: 1}, {x: 3, y: 1, z: 2}} {
		if got := sampleFlyCellFeed(vector{}, end, east, east); len(got) > 0 {
			t.Fatalf("不可用的接线不应提交 %v", got)
		}
	}
}
