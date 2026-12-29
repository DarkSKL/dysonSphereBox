package build

// 文件职责：对照端点朝向投影和动态盒序列分组。
// 使用：单区和跨区根坐标的三种宿主方向。边界：区域错误、单侧机器方向、重用前后的候选编号均须保持。

import (
	"math"
	"slices"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/placement"
)

// TestNativeBeltHeadingProjection 职责：用完整投影的真实弦向独立复算带端朝向。使用：覆盖一端和双端接带。边界：不触碰另一端槽位，不复用上一编码的区域映射。
func TestNativeBeltHeadingProjection(t *testing.T) {
	for _, n := range []int{1, 5, 8} {
		for _, anchor := range []int{-60, 0, 78} {
			e := &surfaceEncoding{rootCoordinates: true, areas: make([]blueprint.Area, n), plan: &SurfacePlan{GridSegment: 200, AnchorLatitudeGrid: anchor}}
			for i := range e.areas {
				e.areas[i] = blueprint.Area{ParentIndex: int8(i - 1), AreaSegments: 200, TropicAnchor: int16(i + 3), AnchorLocalOffsetY: 13}
			}
			cache := &nativeInserterSurfaceCache{encoding: e}
			for i := range n * 12 {
				x := float32(i) * .125
				r := blueprint.Building{AreaIndex: int8(i % n), LocalOffset: blueprint.Point{X: x, Y: .125, Z: .5}, LocalOffset2: blueprint.Point{X: x + 1.5, Y: 2, Z: .625}, Yaw: 13, Yaw2: 270}
				end := r
				end.LocalOffset = r.LocalOffset2
				world, err := e.surfaceWorldPositions([]blueprint.Building{r, end})
				if err != nil {
					t.Fatal(err)
				}
				direction := placement.Vector{world[1].x - world[0].x, world[1].y - world[0].y, world[1].z - world[0].z}
				for _, belt := range [][2]bool{{true, false}, {false, true}, {true, true}} {
					got, err := cache.nativeBeltEndHeading(r, belt[0], belt[1])
					if err != nil {
						t.Fatal(err)
					}
					angles := [2]float32{r.Yaw, r.Yaw2}
					for side, point := range world {
						if belt[side] {
							frame, err := e.recordPose(point, 0, 0, 0)
							if err != nil {
								t.Fatal(err)
							}
							angles[side] = float32(math.Mod(math.Atan2(direction.Dot(frame.axes[0]), direction.Dot(frame.axes[2]))*180/math.Pi+360, 360))
						}
					}
					if got.Yaw != angles[0] || got.Yaw2 != angles[1] || r.LocalOffset != got.LocalOffset || r.LocalOffset2 != got.LocalOffset2 {
						t.Fatalf("区域 %d 锚点 %d 宿主 %v，朝向 %v/%v 期望 %v", i%n, anchor, belt, got.Yaw, got.Yaw2, angles)
					}
				}
			}
			r := blueprint.Building{AreaIndex: int8(n)}
			_, expected := e.surfaceWorldPositions([]blueprint.Building{r, r})
			_, err := cache.nativeBeltEndHeading(r, true, false)
			if expected == nil || err == nil || err.Error() != expected.Error() {
				t.Fatalf("非法区域错误变化 %v 与 %v", expected, err)
			}
		}
	}
}

// TestNativeInserterGeometryScratch 职责：确保跨臂共享的临时索引不会改变候选几何分组。使用：依次构造空盒、重复单盒和多盒。边界：构图保存的分组不得被后一次清表覆盖。
func TestNativeInserterGeometryScratch(t *testing.T) {
	a, b := placement.OwnedBox{Owner: 1}, placement.OwnedBox{Owner: 2}
	b.Geometry.Center[0] = 1
	steps := make(map[nativeInserterGeometryStep]int)
	groups := make(map[int]int)
	left := nativeInserterGeometries(nativeInserterDomain{choices: []nativeInserterChoice{{boxes: []placement.OwnedBox{a, b}}, {}, {boxes: []placement.OwnedBox{a}}, {boxes: []placement.OwnedBox{a, b}}}}, steps, groups)
	right := nativeInserterGeometries(nativeInserterDomain{choices: []nativeInserterChoice{{boxes: []placement.OwnedBox{b}}, {boxes: []placement.OwnedBox{b}}, {}}}, steps, groups)
	if !slices.Equal(left.choices, []int{0, 1, 2, 0}) || !slices.Equal(right.choices, []int{0, 0, 1}) || len(left.boxes[0]) != 2 || len(right.boxes[1]) != 0 {
		t.Fatalf("分组异常 %v %v", left.choices, right.choices)
	}
}
