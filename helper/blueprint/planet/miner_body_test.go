package planet

// 文件职责：用原三轴点盒距离核对矿机机翼、机身和支脚的筛选。边界样本含两个相邻浮点值，确保相切面与原版保持一致。

import (
	"math"
	"testing"

	"DysonSphereBox/helper/blueprint/build/placement"
)

func referenceMinerHitsSphere(delta, right, up, forward placement.Vector, shapes []placement.Collider, reach, radius float64) bool {
	if delta.Dot(delta) > reach*reach {
		return false
	}
	local := [3]float64{delta.Dot(right), delta.Dot(up), delta.Dot(forward)}
	for _, shape := range shapes {
		distance := 0.
		for axis, value := range local {
			gap := max(0, math.Abs(value-float64(shape.Position[axis]))-float64(shape.Extents[axis]))
			distance += gap * gap
		}
		if distance <= radius*radius {
			return true
		}
	}
	return false
}

func TestMinerColliderSphereDistance(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	right, up, forward := placement.Vector{1, 0, 0}, placement.Vector{0, 1, 0}, placement.Vector{0, 0, 1}
	for _, model := range [][2]int16{{2301, 57}, {2316, 256}} {
		shapes, err := catalog.Shapes(model[0], model[1])
		if err != nil {
			t.Fatal(err)
		}
		for _, shape := range shapes {
			for _, r := range []float64{.54, 1.54} {
				for axis := 0; axis < 3; axis++ {
					for _, sign := range []float64{-1, 1} {
						delta := placement.Vector{float64(shape.Position[0]), float64(shape.Position[1]), float64(shape.Position[2])}
						at := delta[axis] + sign*(float64(shape.Extents[axis])+r)
						for _, sample := range []float64{math.Nextafter(at, math.Inf(-1)), at, math.Nextafter(at, math.Inf(1))} {
							delta[axis] = sample
							// 单盒可避免更大的相邻建造盒遮盖边界退化。
							box := []placement.Collider{shape}
							got := minerHitsSphere(delta, right, up, forward, box, 40, r)
							if want := referenceMinerHitsSphere(delta, right, up, forward, box, 40, r); got != want {
								t.Fatalf("矿机 %d，轴 %d，球心 %v 半径 %g：得到 %v，应为 %v", model[0], axis, delta, r, got, want)
							}
						}
					}
				}
			}
		}
	}
}

// BenchmarkMinerBodySphere 在同一组矿石相对坐标上测量两种点盒判断，矿石高度覆盖机翼以下和机身边界。
func BenchmarkMinerBodySphere(b *testing.B) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		b.Fatal(err)
	}
	shapes, err := catalog.Shapes(2316, 256)
	if err != nil {
		b.Fatal(err)
	}
	var samples []placement.Vector
	for x := -12; x <= 12; x++ {
		for z := -20; z <= 20; z++ {
			samples = append(samples, placement.Vector{float64(x) * 1.17, float64((x*x+z*z)%13)*.18 - .46, float64(z) * .93})
		}
	}
	right, up, front := placement.Vector{1, 0, 0}, placement.Vector{0, 1, 0}, placement.Vector{0, 0, 1}
	for _, tc := range []struct {
		name string
		hits func(placement.Vector, placement.Vector, placement.Vector, placement.Vector, []placement.Collider, float64, float64) bool
	}{{"reference", referenceMinerHitsSphere}, {"height-first", minerHitsSphere}} {
		b.Run(tc.name, func(b *testing.B) {
			n := 0
			for b.Loop() {
				for _, delta := range samples {
					if tc.hits(delta, right, up, front, shapes, 23, .54) {
						n++
					}
				}
			}
			if n == 0 {
				b.Fatal("样本中应有矿石接触机身")
			}
		})
	}
}
