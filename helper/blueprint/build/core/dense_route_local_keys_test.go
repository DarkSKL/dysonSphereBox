package build

// 文件职责：核对局部端口候选的完整有序点列。
// 使用：在窄边界内让多个前缀抵达相同出口，再重复原搜索。边界：重复出口仍应保留不同前缀，完全相同的前缀只能出现一次。

import (
	"context"
	"math"
	"reflect"
	"testing"
)

// TestDenseLocalPortalKeys 职责：检查分数端口的精确身份与候选顺序。使用：含半格边界的两侧浮点值、方向切换及同一出口。边界：本次编号不得泄露到下一次查询，取消仍须立即生效。
func TestDenseLocalPortalKeys(t *testing.T) {
	env := &transportEnvironment{minimum: vector{4, 5, 0}, maximum: vector{5, 6, 32}, densePorts: &denseRoutePortIndex{}, blocked: map[vector]bool{}}
	a, b := &placed{a: vector{4.5, 5.5, 0}}, &placed{a: vector{5, 6, 0}}
	var shared bool
	for j, x := range []float64{4.5, math.Nextafter(4.5, 5), math.Nextafter(4.5, 4)} {
		a.a.x = x
		search := func(ctx context.Context) ([]denseRoutePortal, denseLocalPortalStats) {
			return env.denseLocalPortals(ctx, a, a, b, vector{x: 1}, j%2 == 0, false)
		}
		initial, stats := search(t.Context())
		if len(initial) == 0 || stats.Candidates != len(initial) {
			t.Fatalf("端口 %v 缺少候选 %+v", a.a, stats)
		}
		exact := map[denseLocalPortalKey]bool{}
		exits := map[vector]bool{}
		for _, candidate := range initial {
			n := len(candidate.points)
			if n < 2 || n > denseLocalPortalNodes || candidate.points[0] != a.a || !denseIntegerNode(candidate.points[n-1]) {
				t.Fatalf("短链接口无效 %v", candidate.points)
			}
			k := denseLocalPortalKey{count: n}
			copy(k.points[:], candidate.points)
			if exact[k] {
				t.Fatalf("完整前缀重复 %v", candidate.points)
			}
			exact[k] = true
			last := candidate.points[n-1]
			shared = shared || exits[last]
			exits[last] = true
		}
		again, check := search(t.Context())
		if check != stats || !reflect.DeepEqual(initial, again) {
			t.Fatal("重放时短链次序、代价或预算统计改变")
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if v, s := search(ctx); len(v) != 0 || !s.Canceled {
			t.Fatal("取消后仍在生成短链")
		}
	}
	if !shared {
		t.Fatal("同一出口的不同前缀未得到保留")
	}
}
