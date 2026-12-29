package build

// 文件职责：验证参考低轨在机排外沿换向时保持取放点、地面接头和分层间距。
// 使用：覆盖双层轨、第三物料和喷涂机预留。边界：只检查局部装配，整图仍由原有球面与货物规则验收。

import (
	"math"
	"slices"
	"testing"
)

// checkReferenceRail 职责：逐边核对参考轨方向和带距。使用：复核原始节点与第三轨调整结果。边界：允许变高，禁止前后倒走、斜接和零长边。
func checkReferenceRail(t *testing.T, points []vector) {
	t.Helper()
	for i, q := range points[1:] {
		p := points[i]
		dx, dy, dz := q.x-p.x, q.y-p.y, q.z-p.z
		if dx < 0 || dx != 0 && dy != 0 || dx == 0 && dy == 0 {
			t.Fatalf("参考轨错误转向 %v → %v", p, q)
		}
		length := math.Hypot(math.Hypot(dx, dy)*planarGridLength, dz*1.3333333)
		if !denseSpanLengthAllowed(length * length) {
			t.Fatalf("带距不合法 %.5f 米 %v → %v", length, p, q)
		}
	}
}

// TestReferenceRailEndpoints 职责：保持低层轨道两端的来源位置与取放锚点。使用：验证近端、喷涂机地面段和共轨采样终点。边界：独占轨无须额外伸出远端地面带。
func TestReferenceRailEndpoints(t *testing.T) {
	const y, z = 2.425, .125
	for _, test := range []struct {
		left, first, portY float64
		short, coated      bool
	}{
		{4, 5, 1, false, false}, {2, 3, 1, true, false}, {1, 3, 1, false, false}, {10, 12, -3, false, true},
	} {
		last := test.first + 4
		points := referenceTrackPoints([]float64{last, test.first}, y, z, test.portY, test.left, last+1, 0, test.short)
		checkReferenceRail(t, points)
		if points[0] != (vector{0, test.portY, 0}) || !slices.Contains(points, vector{test.first, y, z}) || !slices.Contains(points, vector{last, y, z}) {
			t.Fatalf("地面接口或取放锚点丢失 %v", points)
		}
		want := vector{last + 9, test.portY, 0}
		if test.short {
			want = vector{last + 2, y, z}
		}
		if points[len(points)-1] != want {
			t.Fatalf("末端 %v，预期为 %v", points[len(points)-1], want)
		}
		if test.coated && (!slices.Contains(points, vector{2, test.portY, 0}) || !slices.Contains(points, vector{4, test.portY, 0})) {
			t.Fatal("喷涂机需要的地面直轨丢失")
		}
	}
}

// TestReferenceRailThirdPhase 职责：验证第三轨只沿纵向错开节点。使用：覆盖半格换轨列和同位采样点。边界：接头冲突时必须拒绝，不能削去拐点或切换为斜带。
func TestReferenceRailThirdPhase(t *testing.T) {
	const y = 2.425
	tracks := func(portY, z, inset float64) []vector {
		return referenceTrackPoints([]float64{5, 9}, y, z, portY, 4, 10, inset, false)
	}
	rail := func(points []vector) []*placed {
		var nodes []*placed
		for _, p := range points {
			nodes = append(nodes, &placed{a: p})
		}
		return nodes
	}
	l := &line{inputs: [][]*placed{rail(tracks(1, .125, 0))}, outputs: [][]*placed{rail(tracks(4, .5, 0))}}
	b := builder{}
	for _, portY := range []float64{-2, 7} {
		source := tracks(portY, .3125, .5)
		shape, err := b.referenceThirdTrack(l, source)
		if err != nil {
			t.Fatal(err)
		}
		checkReferenceRail(t, shape)
		if shape[0] != source[0] || shape[len(shape)-1] != source[len(source)-1] || !slices.Contains(shape, vector{.5, y, .3125}) {
			t.Fatalf("第三轨丢失固定换轨点 %v", shape)
		}
		for _, p := range shape {
			for _, track := range [][]*placed{l.inputs[0], l.outputs[0]} {
				for _, node := range track {
					q := node.a
					if math.Hypot(math.Hypot(q.x-p.x, q.y-p.y)*planarGridLength, (q.z-p.z)*1.3333333) < .35 {
						t.Fatal("第三轨节点与原带过近", p, q)
					}
				}
			}
		}
		blocked := *l
		blocked.inputs = [][]*placed{{{a: vector{.5, y, .3125}}}}
		if _, err := b.referenceThirdTrack(&blocked, source); err == nil {
			t.Fatal("固定换轨点被占用仍然通过")
		}
	}
}
