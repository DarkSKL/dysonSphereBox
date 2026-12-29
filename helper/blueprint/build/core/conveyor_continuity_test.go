package build

// 文件职责：回归轴向接驳、临时前缀及占位裁剪的边界。
// 使用：直接检查轨向和占位代价，避免生成器选中其他可行布局掩盖退化。边界：不以软占位替代建造校验。

import (
	"slices"
	"testing"
)

// TestConveyorClearanceRail 职责：只允许沿已有直轨调距。使用：覆盖两个方向及斜接、回折、升降。边界：相同端点不可推断朝向。
func TestConveyorClearanceRail(t *testing.T) {
	for _, d := range []vector{{1, 0, 0}, {-1, 0, 0}, {0, 1, 0}, {0, -1, 0}} {
		a, b, z := vector{-d.x, -d.y, 2}, vector{z: 2}, vector{d.x, d.y, 2}
		if got := clearanceRail(a, b, z); got != d {
			t.Fatalf("直轨 %v 变为 %v", d, got)
		}
		for _, p := range []vector{a, b, {z: 3}, {x: d.y, y: d.x, z: 2}, {x: d.x + d.y, y: d.y - d.x, z: 2}} {
			if clearanceRail(a, b, p) != (vector{}) || clearanceRail(p, b, a) != (vector{}) {
				t.Fatalf("非直轨 %v %v %v", a, b, p)
			}
		}
	}
}

// TestConveyorPortalPages 职责：检查成批升降前缀在换页和下一轮查询中的独立性。
// 使用：连续延长至超过单页，保留每次结果并复核最终复制。边界：工作区只承诺本轮借用，最终端口不应引用下轮会复写的页。
func TestConveyorPortalPages(t *testing.T) {
	var w densePortalWorkspace
	w.begin()
	var rows [][]vector
	var prefix []vector
	for j := 0; j < 300; j++ {
		prefix = w.extend(prefix, vector{x: float64(j)})
		if cap(prefix) != j+1 {
			t.Fatal("借用前缀的容量越界", j)
		}
		rows = append(rows, prefix)
	}
	for i, p := range rows {
		if !slices.Equal(p, prefix[:i+1]) || p[i].x != float64(i) {
			t.Fatal("扩容改写了同批前缀", i)
		}
	}
	out := w.origins.selectPortals([]densePortalChoice{{prefix: rows[3], end: vector{x: 4}}}, w.levels)
	w.begin()
	w.extend(nil, vector{x: -1})
	if !slices.Equal(out[0].points, prefix[:5]) {
		t.Fatal("返回的端口引用了临时页")
	}
}

// TestConveyorLayerWindow 职责：确保剔除空层时不漏掉负坐标、非整数高度及长升降穿越。
// 使用：从空索引开始向上下两侧扩展，每次重新对照单步和整段判定。边界：只比较已有带路的交点。
func TestConveyorLayerWindow(t *testing.T) {
	var c conveyorOccupancy
	for _, z := range []float64{2, -1.25, -3, 6.5} {
		a, b := vector{-1, 0, z}, vector{0, 0, z}
		if c.segment(a, b) != 0 {
			t.Fatal("插入前空层不应有交点", z)
		}
		u := conveyorTestBelt(vector{-.5, -.5, z})
		u.output = conveyorTestBelt(vector{-.5, .5, z})
		c.add(u)
		if c.segment(a, b) != conveyorCrossCost || c.step(b, a, 0, z == float64(int(z))) != conveyorCrossCost {
			t.Fatal("已落位层被漏掉", z)
		}
	}
	if c.segment(vector{-.5, .125, -9}, vector{-.5, .125, 11}) != conveyorCrossCost {
		t.Fatal("穿过有带层的长竖段被漏掉")
	}
	if c.segment(vector{-1, 0, -4}, vector{0, 0, -4}) != 0 || c.step(vector{-1, 0, 7}, vector{0, 0, 7}, 2, true) != 0 {
		t.Fatal("误用邻层占位")
	}
}
