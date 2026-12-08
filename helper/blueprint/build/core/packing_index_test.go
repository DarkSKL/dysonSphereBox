package build

import (
	"testing"

	"DysonSphereBox/helper/blueprint/build/placement"
)

// temporaryPackingReference 沿用旧的逐桶回调及查询代次；只用于核对新查询和旧结果。
func ordinaryPackingReference(index *packingIndex, shape *packingShape) bool {
	index.query.begin(len(index.shapes))
	return packingShapeCells(*shape, func(cell [3]int) bool {
		for _, n := range index.cells[cell] {
			if !index.query.seen(n) && packingShapesConflict(shape, &index.shapes[n]) {
				return false
			}
		}
		return true
	})
}

// ordinaryPackingFixture 交错放置静态盒、单桶短带与跨正负桶长带。
func ordinaryPackingFixture() (*packingIndex, []packingShape) {
	index := &packingIndex{}
	var queries []packingShape
	for x := -80.; x < 80; x += 5 {
		for z := -32.; z < 32; z += 8 {
			box := placement.Box{Center: placement.Vector{x, 1, z}, Axes: [3]placement.Vector{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}, HalfSize: placement.Vector{1.3, 1.1, 1.9}}
			index.addShape(boxPackingShape("static", box))
			index.addShape(beltPackingShape(placement.Vector{x + 1, .2, z + 2}, placement.Vector{x + 1, .2, z + 3.2}))
			queries = append(queries, boxPackingShape("inserter", box),
				beltPackingShape(placement.Vector{x + .1, .2, z + 2.5}, placement.Vector{x + .9, .2, z + 2.5}),
				beltPackingShape(placement.Vector{x + .5, .2, z - 1}, placement.Vector{x + 4.5, .2, z + 1}),
				beltPackingShape(placement.Vector{x + 2, .2, z + 4.1}, placement.Vector{x + 2.8, .2, z + 4.2}))
		}
	}
	return index, queries
}

// TestOrdinaryPackingQueriesMatchReference 逐个比对两种宽相位，确保仍由真实轮廓决定结果。
func TestOrdinaryPackingQueriesMatchReference(t *testing.T) {
	index, queries := ordinaryPackingFixture()
	var accepted, rejected int
	for i := range queries {
		shape := &queries[i]
		want := ordinaryPackingReference(index, shape)
		if got := index.ordinaryShapeFits(shape); got != want {
			t.Fatalf("查询 %d 得到 %t，需要 %t", i, got, want)
		}
		if want {
			accepted++
		} else {
			rejected++
		}
	}
	if accepted == 0 || rejected == 0 {
		t.Fatalf("样本必须覆盖允许与拒绝，得到 %d/%d", accepted, rejected)
	}
}

func TestOrdinaryContourRechecksAllPartsAfterARejection(t *testing.T) {
	index := &packingIndex{}
	belt := beltPackingShape(placement.Vector{0, 0, 0}, placement.Vector{1, 0, 0})
	index.addShape(belt)
	contour := packingContour{shapes: []packingShape{shiftPackingShape(belt, -8, 0), shiftPackingShape(belt, -4, 0), belt}}
	for _, dx := range []float64{0, 1, 8, 4, 12, 0} {
		want := true
		for _, part := range contour.shapes {
			placed := shiftPackingShape(part, dx, 0)
			if !ordinaryPackingReference(index, &placed) {
				want = false
				break
			}
		}
		if got := index.fits(t.Context(), contour, dx, 0); got != want {
			t.Fatalf("平移 %.1f 格得到 %v，逐件核对为 %v", dx, got, want)
		}
	}
	short := packingContour{shapes: []packingShape{belt}}
	if index.fits(t.Context(), short, 0, 0) || !index.fits(t.Context(), short, 12, 0) {
		t.Fatal("切换短轮廓后的结果与传送带实际位置不符")
	}
}

func BenchmarkOrdinaryPackingQuery(b *testing.B) {
	index, queries := ordinaryPackingFixture()
	for _, repeat := range []bool{true, false} {
		name := "direct"
		if repeat {
			name = "reference"
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				shape := &queries[i%len(queries)]
				if repeat {
					ordinaryPackingReference(index, shape)
				} else {
					index.ordinaryShapeFits(shape)
				}
			}
		})
	}
}
