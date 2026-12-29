package build

// 文件职责：验证普通带终检的紧凑空间桶、稀疏退路和并发缓冲隔离。
// 使用：对照原哈希桶的首次访问顺序及真实带段判决；边界：固定伪随机种子，覆盖起点、负数和越界登记。

import (
	"math/rand"
	"slices"
	"strconv"
	"testing"

	"DysonSphereBox/helper/blueprint/build/placement"
)

// TestWorldGridOrderAndSpill 职责：核对同一查询同时访问哈希格与稠密格；使用：负坐标及跨桶、提前终止和查询计数回绕；边界：不允许同一对象多次送入窄相位。
func TestWorldGridOrderAndSpill(t *testing.T) {
	pos := []vector{{-8, -5, -4}, {5, 9, 2}}
	fast := newOrdinaryCrossingIndex(pos, 256)
	defer releaseOrdinaryCrossingIndex(fast)
	got := &fast.occupied
	if got.compact == nil {
		t.Fatal("没有使用稠密表")
	}
	slow := &worldSpatialIndex{}
	rng := rand.New(rand.NewSource(1605))
	for i := 0; i < 500; i++ {
		p := vector{float64(rng.Intn(24) - 12), float64(rng.Intn(20) - 10), float64(rng.Intn(12) - 6)}
		w := worldSpatialPoint(p, 3)
		for a := range 3 {
			w.high[a] += rng.Intn(3)
		}
		for _, s := range []*worldSpatialIndex{got, slow} {
			if i%4 == 0 {
				s.addPoint(p, 3, i*2)
			} else {
				s.add(w, i*2)
			}
		}
	}
	if len(got.cells) == 0 || len(got.compact.members) == 0 {
		t.Fatal("未覆盖混合查询")
	}
	got.query.serial = ^uint32(0)
	for j := 0; j < 2500; j++ {
		v := vector{float64(rng.Intn(25) - 12), float64(rng.Intn(24) - 10), float64(rng.Intn(14) - 7)}
		cell := worldSpatialNeighbors(v, 3)
		query := func(s *worldSpatialIndex) (bool, []int) {
			var seen []int
			hit := s.any(cell, func(id int) bool { seen = append(seen, id); return j%3 != 0 && id%17 == 0 })
			return hit, seen
		}
		found, ids := query(got)
		expected, ref := query(slow)
		if found != expected || !slices.Equal(ids, ref) {
			t.Fatalf("第%d轮访问次序改变 %v %v", j, ids, ref)
		}
	}
	for _, test := range []struct {
		ps []vector
		n  int
	}{{nil, 40}, {pos, 6}, {pos, 100000}, {[]vector{{}, {1e7, 1e7, 1e7}}, 256}} {
		if _, _, n := ordinaryCrossingCover(test.ps, test.n); n != 0 {
			t.Fatalf("异常体积 %d", n)
		}
	}
}

// TestWorldGridIndependentChecks 职责：将普通图纸带段检查与原索引逐项比较；使用：多组并发借用及归还反复切换大小；边界：碰撞对象、查询计数和窄相位次数完全相同。
func TestWorldGridIndependentChecks(t *testing.T) {
	for worker := 0; worker < 6; worker++ {
		t.Run(strconv.Itoa(worker), func(t *testing.T) {
			t.Parallel()
			rng := rand.New(rand.NewSource(int64(701 + worker)))
			for run := 0; run < 24; run++ {
				n := 150 + run*7
				grid := newOrdinaryCrossingIndex([]vector{{-7, -3, 1}, {9, 10, 6}}, n)
				if grid.occupied.size != 0 || grid.occupied.spanning || len(grid.spans) != 0 || grid.occupied.compact == nil {
					t.Fatal("非独立初始状态")
				}
				ref := ordinaryBeltSpanIndex{}
				for i := 0; i < n; i++ {
					p := placement.Vector{rng.Float64()*15 - 7, rng.Float64()*12 - 2, rng.Float64()*4 + 1}
					q := p.Add(placement.Vector{rng.Float64()*2 - 1, rng.Float64()*2 - 1, rng.Float64()*2 - 1})
					if i%8 == 0 {
						q = p
					}
					probe := boundOrdinaryBelt(surfaceBeltSpan{indices: [2]int32{int32(i), int32(i + 1)}, ends: [2]placement.Vector{p, q}})
					hit, vis, num := grid.crossing(probe)
					want, expected, tested := ref.crossing(probe)
					if hit != want || vis != expected || num != tested {
						t.Fatalf("检查%d 带段%d 冲突%v/%v 次数%d/%d %d/%d", run, i, hit, want, vis, expected, num, tested)
					}
					ref.add(probe)
					grid.add(probe)
				}
				releaseOrdinaryCrossingIndex(grid)
			}
		})
	}
}

// BenchmarkWorldGridCrossings 职责：分离终检登记与交叉查询开销；使用：同一组确定三维线段比较哈希与紧凑索引；边界：不计入真实蓝图搜索时间。
func BenchmarkWorldGridCrossings(b *testing.B) {
	var belts []ordinaryBeltBounds
	for i := range 2500 {
		p := placement.Vector{float64(i%50) * 1.25, 0, float64(i/50) * 1.25}
		q := p.Add(placement.Vector{1.25, 0, 0})
		belts = append(belts, boundOrdinaryBelt(surfaceBeltSpan{indices: [2]int32{int32(i), int32(i + 1)}, ends: [2]placement.Vector{p, q}}))
	}
	for _, variant := range []string{"hash", "grid"} {
		b.Run(variant, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				var idx *ordinaryBeltSpanIndex
				if variant == "grid" {
					idx = newOrdinaryCrossingIndex([]vector{{}, {63, 0, 63}}, len(belts))
				} else {
					idx = &ordinaryBeltSpanIndex{spans: make([]ordinaryBeltBounds, 0, len(belts))}
				}
				for _, belt := range belts {
					if hit, _, _ := idx.crossing(belt); hit >= 0 {
						b.Fatal(hit)
					}
					idx.add(belt)
				}
				releaseOrdinaryCrossingIndex(idx)
			}
		})
	}
}
