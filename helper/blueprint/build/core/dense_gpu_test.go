package build

import (
	"testing"

	"DysonSphereBox/helper/blueprint/build/placement"
)

func TestGPUWitnessRequiresExactPackingConflict(t *testing.T) {
	a := beltPackingShape(placement.Vector{0, 0, 0}, placement.Vector{5, 0, 5})
	b := beltPackingShape(placement.Vector{0, 0, 3}, placement.Vector{2, 0, 5})
	p := &packingIndex{}
	p.addShape(b)
	contour := packingContour{shapes: []packingShape{a}}
	w := packingWitnesses{cells: []uint32{0xffffffff}, width: 1, moving: []int{0}, fixed: []int{0}}
	// 两条斜带包围盒相交，线段有间隙。即使设备给出证据也必须保留这个落点。
	for _, dy := range []float64{0, 3 / planarGridLength} {
		if got, want := w.conflicts(0, 0, 0, dy, contour.shapes, p.shapes), !p.fits(t.Context(), contour, 0, dy); got != want {
			t.Fatalf("带段平移 %v 的设备证据与 CPU 碰撞检查不一致", dy)
		}
	}
}
