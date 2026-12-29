package build

// 文件职责：对照原始逐候选盒相交测试检查压缩位图。
// 使用：运行核心包测试；边界：只验证候选相容性，不更改合法域或求解预算。

import (
	"DysonSphereBox/helper/blueprint/build/placement"
	"context"
	"testing"
)

// TestNativeMatrixMatchesAllEndpointPairs 职责：核对多盒、空盒、重复和跨字分组的双向索引；使用：核心回归；边界：盒几何相同但拥有者不同仍以原相交规则为准。
func TestNativeMatrixMatchesAllEndpointPairs(t *testing.T) {
	box := func(owner, slot int) placement.OwnedBox {
		return placement.OwnedBox{Owner: owner, Geometry: placement.Box{
			Center:   placement.Vector{float64(slot % 8), float64(slot / 8), 0},
			HalfSize: placement.Vector{0.3, 0.3, 0.3},
			Axes:     [3]placement.Vector{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}},
		}}
	}
	domains := make([]nativeInserterDomain, 4)
	for i, n := range []int{17, 9, 21, 7} {
		for k := 0; k < 3*n; k++ {
			slot := (k*5 + i) % n
			var boxes []placement.OwnedBox
			if slot != 0 {
				if i == 3 {
					slot += 128
				}
				boxes = append(boxes, box(i*1000+k, slot))
				if slot%3 == 0 {
					boxes = append(boxes, box(i*1000+k, slot+1))
				}
			}
			domains[i].choices = append(domains[i].choices, nativeInserterChoice{boxes: boxes})
		}
	}
	graph, err := nativeInserterConflictGraph(context.Background(), domains)
	if err != nil {
		t.Fatal(err)
	}
	for i, d := range domains {
		for j, o := range domains {
			if i == j {
				continue
			}
			var edge *nativeInserterConflictEdge
			for _, e := range graph[i] {
				if e.left == j || e.right == j {
					edge = e
				}
			}
			for a, left := range d.choices {
				for b, right := range o.choices {
					want := nativeInserterGeometryConflict(left.boxes, right.boxes)
					got := edge != nil && edge.clashes(i, a, b)
					if want != got {
						t.Fatalf("domain=%d,%d choice=%d,%d got=%v want=%v", i, j, a, b, got, want)
					}
				}
			}
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if graph, err := nativeInserterConflictGraph(ctx, domains); graph != nil || err != context.Canceled {
		t.Fatalf("cancel graph=%v err=%v", graph, err)
	}
}
