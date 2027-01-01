package placement

import "testing"

// 同一长盒跨越多个格，同一建筑也可能有多个盒；两种情形的候选计数与首个真实撞对须分别保留。
func TestFirstConflictAcrossCells(t *testing.T) {
	box := func(owner int, y float64) OwnedBox {
		return OwnedBox{Owner: owner, Geometry: Box{
			Center: Vector{0, y, 0}, HalfSize: Vector{9, .5, 4},
			Axes: [3]Vector{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}},
		}}
	}
	boxes := []OwnedBox{box(17, 0), box(17, 0), box(29, 1.5), box(41, 1.6)}
	for _, tc := range []struct{ n, left, right, comparisons int }{{3, -1, -1, 2}, {4, 29, 41, 5}} {
		left, right, stats, err := FirstConflictWithStatistics(t.Context(), boxes[:tc.n])
		if err != nil || left != tc.left || right != tc.right || stats.CandidatePairs != uint64(tc.comparisons) || stats.NarrowPhaseChecks != stats.CandidatePairs {
			t.Fatalf("%d 盒的首个撞对和实际检查数为 %d/%d %+v, %v", tc.n, left, right, stats, err)
		}
	}
}

func TestCellKeyBoundaries(t *testing.T) {
	keys := make(map[uint64]bool)
	edges := []int{-125000, -124999, -1, 0, 1, 124999, 125000}
	for _, x := range edges {
		for _, y := range edges {
			for _, z := range edges {
				key := cellKey(x, y, z)
				if keys[key] {
					t.Fatalf("空间格索引重叠 %d/%d/%d", x, y, z)
				}
				keys[key] = true
			}
		}
	}
}
