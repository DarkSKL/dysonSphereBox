package build

// 文件职责：核对世界空间桶裁剪、跨桶登记与查询顺序。使用：制造装箱、连带和供电的宽相位回归。边界：精确碰撞由各自的原版规则回调决定。

import (
	"slices"
	"testing"
)

// TestWorldSpatialIndexPreservesVisits 将已登记桶的查询与原顺序逐项对照，也检查提前命中。
func TestWorldSpatialIndexPreservesVisits(t *testing.T) {
	t.Run("包围盒起始", func(t *testing.T) { testWorldSpatialVisits(t, false) })
	t.Run("点起始", func(t *testing.T) { testWorldSpatialVisits(t, true) })
}

func testWorldSpatialVisits(t *testing.T, pointFirst bool) {
	t.Helper()
	index := worldSpatialIndex{}
	original := map[[3]int][]int{}
	add := func(r worldSpatialRange, id int) {
		index.add(r, id)
		for x := r.low[0]; x <= r.high[0]; x++ {
			for y := r.low[1]; y <= r.high[1]; y++ {
				for z := r.low[2]; z <= r.high[2]; z++ {
					cell := [3]int{x, y, z}
					original[cell] = append(original[cell], id)
				}
			}
		}
	}
	point := func(cell [3]int, id int) {
		index.addPoint(vector{float64(cell[0]) + .5, float64(cell[1]) + .5, float64(cell[2]) + .5}, 1, id)
		original[cell] = append(original[cell], id)
	}
	if pointFirst {
		point([3]int{-3, 1, 2}, 6)
	}
	add(worldSpatialRange{[3]int{-3, 0, 2}, [3]int{-2, 2, 4}}, 4)
	if !pointFirst {
		point([3]int{-3, 1, 2}, 6)
	}
	add(worldSpatialRange{[3]int{-3, 0, 1}, [3]int{-1, 1, 3}}, 7)
	point([3]int{4, -6, 1}, 2)
	const edge = 1 << 20
	add(worldSpatialRange{[3]int{-edge - 1, 1, 2}, [3]int{-edge, 1, 2}}, 8)
	add(worldSpatialRange{[3]int{edge - 1, 1, 2}, [3]int{edge, 1, 2}}, 9)
	point([3]int{0, 2, edge * 5}, 10)
	for _, r := range []worldSpatialRange{
		{[3]int{-3, 1, 2}, [3]int{-3, 1, 2}}, {[3]int{-20, -10, -10}, [3]int{-3, 0, 1}},
		{[3]int{-11, -11, -11}, [3]int{-8, 8, 11}}, {[3]int{-10, -10, -10}, [3]int{10, 10, 10}},
		{[3]int{-3, 0, 2}, [3]int{-1, 0, 2}}, {[3]int{0, 0, 1}, [3]int{2, 1, 2}},
		{[3]int{-edge - 2, 0, 1}, [3]int{-edge + 2, 2, 3}},
		{[3]int{edge - 2, 0, 1}, [3]int{edge + 2, 2, 3}},
		{[3]int{0, 2, edge * 5}, [3]int{0, 2, edge * 5}},
	} {
		for _, stop := range []int{-1, 2, 4, 6, 7, 8, 9, 10} {
			var want, got []int
			seen := map[int]bool{}
			r.each(func(cell [3]int) bool {
				for _, id := range original[cell] {
					if seen[id] {
						continue
					}
					seen[id] = true
					want = append(want, id)
					if id == stop {
						return false
					}
				}
				return true
			})
			hit := index.any(r, func(id int) bool { got = append(got, id); return id == stop })
			if hit != slices.Contains(want, stop) || !slices.Equal(want, got) {
				t.Fatalf("桶范围 %+v 截至 %d 的访问为 %v，原顺序 %v", r, stop, got, want)
			}
		}
	}
}

// TestWorldPointSpatialVisits 与独立三元键点索引比较同桶、边界和提前命中的访问顺序。
func TestWorldPointSpatialVisits(t *testing.T) {
	var packed worldPointSpatialIndex
	var original worldSpatialIndex
	const edge = 1 << 20
	points := []vector{
		{edge + 1.5, 2, 3}, {-1.9, 4, 2}, {-1.2, 4, 2}, {-0.5, 4, 2},
		{edge - .5, 2, 3}, {edge + .5, 2, 3}, {-edge - .5, -4, -2}, {-edge + .5, -4, -2},
		{2, -edge - .5, 0}, {2, 0, edge + .5},
	}
	for i, point := range points {
		packed.addPoint(point, 1, i)
		original.addPoint(point, 1, i)
	}
	for _, point := range append(points, vector{100, 100, 100}) {
		for _, query := range []worldSpatialRange{worldSpatialPoint(point, 1), worldSpatialNeighbors(point, 1)} {
			for stop := -1; stop < len(points); stop++ {
				var want, got []int
				a := original.any(query, func(id int) bool { want = append(want, id); return id == stop })
				b := packed.any(query, func(id int) bool { got = append(got, id); return id == stop })
				if a != b || !slices.Equal(want, got) {
					t.Fatalf("范围 %+v 截至 %d 的结果为 %t %v，三元键为 %t %v", query, stop, b, got, a, want)
				}
			}
		}
	}
}
