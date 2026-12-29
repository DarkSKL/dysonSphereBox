package conveyor

// 文件职责：用小型真实有向图和朴素两两枚举核对线段空间索引。
// 使用：覆盖跨区、分层、升降、端点和交叉。边界：同高中心线不是游戏碰撞体。

import (
	"context"
	"errors"
	"math"
	"math/rand/v2"
	"testing"
)

// TestConveyorContacts 职责：分开断言同高交叉和共线重叠。使用：所有例子由独立物理实体组成。边界：不把汇流、共享实体或仅方向相接计入穿越。
func TestConveyorContacts(t *testing.T) {
	for _, s := range []struct {
		name      string
		path      []Track
		crossings int
		length    float64
	}{
		{"交叉", []Track{{X: -1, Next: 1}, {X: 1, Next: -1}, {Y: -1, Next: 3}, {Y: 1, Next: -1}}, 1, 0},
		{"半层交错", []Track{{Next: 1}, {X: 1, Z: .5, Next: -1}, {Z: .5, Next: 3}, {X: 1, Next: -1}}, 1, 0},
		{"反向不同长", []Track{{X: 0, Next: 1}, {X: 2, Z: 1, Next: -1}, {X: 1.5, Z: .2, Next: 3}, {X: .5, Z: .8, Next: -1}}, 1, 0},
		{"斜坡同轴分层", []Track{{X: 0, Next: 1}, {X: 2, Z: 1, Next: -1}, {X: 1.5, Z: 1, Next: 3}, {X: .5, Z: 1, Next: -1}}, 0, 0},
		{"斜坡端碰端", []Track{{Next: 1}, {X: 1, Z: .5, Next: -1}, {Z: 1, Next: 3}, {X: 1, Z: .5, Next: -1}}, 0, 0},
		{"斜坡同高", []Track{{X: -1, Next: 1}, {X: 1, Z: 2, Next: -1}, {Y: -1, Z: 1, Next: 3}, {Y: 1, Z: 1, Next: -1}}, 1, 0},
		{"斜坡分层", []Track{{X: -1, Next: 1}, {X: 1, Z: 2, Next: -1}, {Y: -1, Next: 3}, {Y: 1, Next: -1}}, 0, 0},
		{"异区", []Track{{X: -1, Next: 1}, {X: 1, Next: -1}, {Y: -1, Area: 1, Next: 3}, {Y: 1, Area: 1, Next: -1}}, 0, 0},
		{"跨区出边", []Track{{X: -1, Next: 1}, {X: 1, Area: 1, Next: -1}, {Y: -1, Next: 3}, {Y: 1, Next: -1}}, 0, 0},
		{"重叠反向", []Track{{X: -1, Next: 1}, {X: 1, Next: -1}, {X: 2, Next: 3}, {X: .25, Next: -1}}, 0, .75},
		{"重叠斜坡", []Track{{X: -1, Next: 1}, {X: 1, Z: 2, Next: -1}, {X: 2, Z: 3, Next: 3}, {X: 0, Z: 1, Next: -1}}, 0, 1},
		{"端点相触", []Track{{X: -1, Next: 1}, {Next: -1}, {Y: -1, Next: 3}, {Y: 1, Next: -1}}, 0, 0},
		{"相切折角", []Track{{X: -1, Next: 1}, {Next: 2}, {X: -1, Y: 1, Next: -1}, {Y: -1, Next: 4}, {Y: 1, Next: -1}}, 0, 0},
		{"穿越端点", []Track{{X: -1, Next: 1}, {Next: 2}, {X: 1, Next: -1}, {Y: -1, Next: 4}, {Y: 1, Next: -1}}, 1, 0},
		{"穿越双端点", []Track{{X: -1, Next: 1}, {Next: 2}, {X: 1, Next: -1}, {Y: -1, Next: 4}, {Next: 5}, {Y: 1, Next: -1}}, 1, 0},
		{"合法汇流", []Track{{X: -1, Next: 1}, {Next: 2}, {X: 1, Next: -1}, {Y: -1, Next: 1}}, 0, 0},
		{"仅垂直", []Track{{X: -1, Next: 1}, {X: 1, Next: -1}, {Z: -1, Next: 3}, {Z: 1, Next: -1}}, 0, 0},
	} {
		got, err := Inspect(context.Background(), s.path)
		if err != nil || got.Crossings != s.crossings || math.Abs(got.Overlap-s.length) > 1e-7 {
			t.Errorf("%s 得到 %+v，%v", s.name, got, err)
		}
		if s.crossings > 0 || s.length > 0 {
			if got.First == got.Second || got.First < 0 || got.Second >= len(s.path) {
				t.Errorf("%s 未能定位 %+v", s.name, got)
			}
		}
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if _, err := Inspect(ctx, make([]Track, 2)); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消未传递 %v", err)
	}
}

// TestConveyorContactIndex 职责：与逐对比较的结果逐图对照。使用：固定种子覆盖负坐标、斜交、几何退化和远端。边界：本测试专检索引的漏计与重计。
func TestConveyorContactIndex(t *testing.T) {
	rng := rand.New(rand.NewPCG(41, 73))
	for n := 1; n <= 64; n++ {
		tracks := make([]Track, 2*n)
		prev := make([]int, 2*n)
		for i := 0; i < 2*n; i += 2 {
			x, y := float64(rng.IntN(17)-8), float64(rng.IntN(17)-8)
			dx, dy := float64(rng.IntN(13)-6)/2, float64(rng.IntN(13)-6)/2
			tracks[i], tracks[i+1] = Track{X: x, Y: y, Next: i + 1}, Track{X: x + dx, Y: y + dy, Next: -1}
			prev[i+1] = i + 1
		}
		var want Contacts
		for i := 0; i < len(tracks); i += 2 {
			if tracks[i].X == tracks[i+1].X && tracks[i].Y == tracks[i+1].Y {
				continue
			}
			for j := 0; j < i; j += 2 {
				if tracks[j].X == tracks[j+1].X && tracks[j].Y == tracks[j+1].Y {
					continue
				}
				contactPair(tracks, prev, i, j, &want)
			}
		}
		got, err := Inspect(context.Background(), tracks)
		if err != nil || got.Crossings != want.Crossings || math.Abs(got.Overlap-want.Overlap) > 1e-7 {
			t.Fatalf("段数 %d，索引 %+v，枚举 %+v，错误 %v", n, got, want, err)
		}
	}
}

// TestConveyorPosts 职责：同时覆盖陡坡、纯升降及端点相接。使用：按物理带边复核。边界：不同区和不同高度互不影响。
func TestConveyorPosts(t *testing.T) {
	for i, c := range []struct {
		from, to Track
		want     int
	}{
		{Track{X: -1}, Track{X: 1, Z: 2}, 1},
		{Track{X: -1, Z: 3}, Track{X: 1, Z: 3}, 0},
		{Track{X: -1, Y: .1}, Track{X: 1, Y: .1}, 0},
		{Track{Z: 1}, Track{Z: 3}, 1},
		{Track{Z: 2}, Track{Z: 3}, 0},
		{Track{}, Track{X: 1}, 0},
		{Track{Z: 1}, Track{Y: 1}, 1},
		{Track{X: -1, Area: 1}, Track{X: 1, Area: 1}, 0},
	} {
		for _, swap := range []bool{false, true} {
			p := []Track{{}, {Z: 2}, c.from, c.to}
			if swap {
				p[0], p[1], p[2], p[3] = p[2], p[3], p[0], p[1]
			}
			p[0].Next, p[1].Next, p[2].Next, p[3].Next = 1, -1, 3, -1
			got, err := Inspect(t.Context(), p)
			if err != nil || got.Vertical != c.want || got.Crossings != 0 || got.Overlap != 0 || c.want > 0 && got.First == got.Second {
				t.Fatalf("第%d组交换%t，得到%+v %v", i, swap, got, err)
			}
		}
	}
}
