package build

// 文件职责：复核工艺板的静态接缝与同高塔角净空。
// 使用：原型目录和正规几何函数。边界：不跳过完整工厂的产量或最终球面检查。

import (
	"context"
	"testing"

	"DysonSphereBox/helper/blueprint"
)

// TestStripSeamStatic 职责：比较接缝预筛和完整旋转后的静态检查。使用：覆盖负坐标、交错、反向和非默认占地。边界：未知姿态保留回退。
func TestStripSeamStatic(t *testing.T) {
	b, err := newBuilder(Setting{BeltLv: 3})
	if err != nil {
		t.Fatal(err)
	}
	m := b.make(2303, 0, 1, 0)
	m.layoutFootprint = &[2]vector{{-4, -3, 0}, {1, 2, 0}}
	b.make(2313, 3.5, 1, 0)
	b.make(2003, 4.5, -.5, 0)
	fixed := newStripSeamStatic(b)
	ctx := t.Context()
	var hits, clear int
	for _, turn := range []int{0, 2} {
		for _, y := range []float64{0, -1, 1.5, 4.25, 20} {
			ps := []stripFieldGroupPose{{group: b, x: 1, y: -.75}, {group: b, x: 1.5, y: y, turn: turn}}
			var rs []blueprint.Building
			for _, p := range ps {
				body := clonePlacedSlice(newFinalizationCloner(), b.all)
				rotatePlacedQuarter(body, p.turn)
				low, _ := bounds(body)
				if low != fixed.low[p.turn/2] {
					t.Fatalf("静态预筛未保留实际占地 %v 与 %v", low, fixed.low[p.turn/2])
				}
				shift(body, p.x-low.x, p.y-low.y, 0)
				for _, entity := range body {
					rs = append(rs, entity.geometryRecord(int32(len(rs))))
				}
			}
			want := newPlanarRuleEncoding().validateStaticColliders(ctx, rs) != nil
			if fixed.collides(ctx, ps) != want {
				t.Fatalf("完整与静态检查不同，朝向%d，纵坐标%g", turn, y)
			}
			if want {
				hits++
			} else {
				clear++
			}
		}
	}
	if hits == 0 || clear == 0 || m.a != (vector{0, 1, 0}) || m.record.Yaw != 90 {
		t.Fatal("未覆盖碰撞、分离或原组被修改")
	}
	if fixed.collides(ctx, []stripFieldGroupPose{{group: b}, {group: b, turn: 1}}) {
		t.Fatal("未知姿态应交给整组验证")
	}
}

// TestStripCornerApproach 职责：实测塔角相邻节点的完整球净距。使用：两端固定，分别测量同长与独立引线。边界：不改变端点，不处理跨层。
func TestStripCornerApproach(t *testing.T) {
	b, err := newBuilder(Setting{BeltLv: 3})
	if err != nil {
		t.Fatal(err)
	}
	b.make(2104, 0, 0, 0)
	a := b.make(2003, 0, 4, 0)
	c := b.make(2003, -3.15, 2.73, 0)
	w := stripWire{from: stripPort{tip: a, inner: &placed{a: vector{0, 3.5, 0}}}, to: stripPort{tip: c, inner: &placed{a: vector{-4.15, 2.73, 0}}, input: true}}
	line := stripCurveParts([]vector{a.a, {0, 5.1, 0}, {-2.05, 5.1, 0}, {-2.05, 2.73, 0}, c.a})
	boxes := b.stripTowerCorners()
	if len(boxes) == 0 || boxes.clear(line) {
		t.Fatal("没有检出塔角贴带")
	}
	got := boxes.approach(t.Context(), b, nil, w, line)
	if !boxes.clear(got) || !stripAxisAligned(got) || !stripStraightEnds(w.from, w.to, got) || len(got) > len(line) || got[0] != a.a || got[len(got)-1] != c.a {
		t.Fatalf("替代塔口接线不符 %v", got)
	}
	if len(b.all) != 3 || a.output != nil {
		t.Fatal("试排泄漏了实体或连接")
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if fallback := boxes.approach(canceled, b, nil, w, line); &fallback[0] != &line[0] {
		t.Fatal("取消后仍替换控制线")
	}
	line[2].z = 1
	if fallback := boxes.approach(t.Context(), b, nil, w, line); &fallback[0] != &line[0] {
		t.Fatal("静态转角规划改动跨层控制线")
	}
}

// TestStripOpposedCorners 职责：复核相背端口的塔角回接。使用：一格间距和两种正交朝向。边界：不移动接头或新增节点。
func TestStripOpposedCorners(t *testing.T) {
	for turn := 0; turn < 2; turn++ {
		b, err := newBuilder(Setting{BeltLv: 3})
		if err != nil {
			t.Fatal(err)
		}
		point := func(x, y float64) vector {
			if turn == 0 {
				return vector{x, y, 0}
			}
			return vector{-y, x, 0}
		}
		makeBelt := func(p vector) *placed { return b.make(2003, p.x, p.y, 0) }
		b.make(2104, 0, 0, 0)
		a, c := makeBelt(point(-4, -1)), makeBelt(point(-4, -2))
		w := stripWire{from: stripPort{tip: a, inner: &placed{a: point(-3, -1)}}, to: stripPort{tip: c, inner: &placed{a: point(-5, -2)}, input: true}}
		line := []vector{a.a, point(-4.65, -1), point(-4.65, -1.5), point(-3.35, -1.5), point(-3.35, -2), c.a}
		boxes := b.stripTowerCorners()
		if boxes.clear(line) {
			t.Fatal("没有检出相背端口贴塔")
		}
		got := boxes.approach(t.Context(), b, nil, w, line)
		if !boxes.clear(got) || !stripAxisAligned(got) || !stripStraightEnds(w.from, w.to, got) || len(got) > len(line) || got[0] != a.a || got[len(got)-1] != c.a {
			t.Fatalf("相背端口回接不合格 %v", got)
		}
	}
}
