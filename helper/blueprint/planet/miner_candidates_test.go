package planet

// 文件职责：对照旧枚举的位姿、次序及复用成本。
// 使用：原班次序与提前返回回归；边界：碰撞与输送由现有矿机实装测试覆盖。

import (
	"context"
	"iter"
	"math"
	"reflect"
	"slices"
	"testing"

	"DysonSphereBox/helper/blueprint/build/geometry"
)

// TestReverseMinerSeedsPreservesNativeCandidateSet 改变煤矿位姿的先后，不增加位姿、变更朝向或改用已占矿点。
func TestReverseMinerSeedsPreservesNativeCandidateSet(t *testing.T) {
	points := []veinPoint{{item: 1006, p: Position{Longitude: .4}}, {item: 1006, p: Position{Longitude: 1.6}},
		{item: 1006, p: Position{Longitude: 2.4}, occupied: true}, {item: 1001, p: Position{Longitude: 3.5}}}
	type location struct {
		pos Position
		yaw float64
	}
	measure := func(Position, float64) *minerCandidate { return &minerCandidate{} }
	run := func(reverse bool) (map[location]bool, location) {
		s := minerSearch{reverseSeeds: reverse}
		var first location
		found := map[location]bool{}
		for pose := range s.candidates(t.Context(), 1006, points, 1, true, false, measure) {
			at := location{pose.position, pose.yaw}
			if len(found) == 0 {
				first = at
			}
			found[at] = true
		}
		return found, first
	}
	a, x := run(false)
	b, y := run(true)
	if len(a) == 0 || !reflect.DeepEqual(a, b) || x == y {
		t.Fatalf("候选顺序或集合异常：%d/%d，%+v / %+v", len(a), len(b), x, y)
	}
}

// minerReference 枚举优化前的几何与缓存读取顺序。使用：同输入作逐项对照；边界：保留原来的浮点运算和查表。
func minerReference(ctx context.Context, points []veinPoint, owners uint8, fine, reverse bool, sites map[minerSite]*minerCandidate, measure func(Position, float64) *minerCandidate) iter.Seq[minerPose] {
	return func(yield func(minerPose) bool) {
		step, _ := geometry.LatitudeStep32(geometry.Vanilla200)
		headings := [4]float64{90, -90, 0, 180}
		if reverse {
			headings = [4]float64{-90, 90, 180, 0}
		}
		lateral, radial := minerCoarseLateral, minerCoarseRadial
		if fine {
			lateral, radial = minerFineLateral, minerFineRadial
		}
		for _, seed := range points {
			if ctx.Err() != nil {
				return
			}
			if seed.item != 1001 || seed.kind == 7 || seed.occupied || seed.newMiners >= owners {
				continue
			}
			for _, dy := range lateral {
				seedGrid := math.Round(seed.p.Latitude / float64(step))
				latitude := (seedGrid + dy) * float64(step)
				if math.Abs(latitude) > 1.52 {
					continue
				}
				longitudeStep, err := geometry.PasteLongitudeStep32(geometry.Radians(latitude), geometry.Vanilla200)
				if err != nil {
					continue
				}
				for _, yaw := range headings {
					east, north := math.Round(math.Sin(yaw*math.Pi/180)), math.Round(math.Cos(yaw*math.Pi/180))
					for _, dx := range radial {
						candidateLatitude := latitude + north*dx*float64(step)
						candidateStep := longitudeStep
						if north != 0 {
							candidateLatitude = (seedGrid + north*dx) * float64(step)
							candidateStep, err = geometry.PasteLongitudeStep32(geometry.Radians(candidateLatitude), geometry.Vanilla200)
							if err != nil {
								continue
							}
						}
						lonGrid := math.Round(seed.p.Longitude/float64(candidateStep)) + east*dx + math.Abs(north)*dy
						position := Position{Latitude: candidateLatitude, Longitude: lonGrid * float64(candidateStep)}
						key := minerSite{int(math.Round(2 * candidateLatitude / float64(step))), int(2 * lonGrid), int(yaw)}
						site, seen := sites[key]
						if !seen {
							site = measure(position, yaw)
							sites[key] = site
						}
						if site != nil && !site.blocked && !yield(minerPose{position, yaw, float64(candidateStep), site}) {
							return
						}
					}
				}
			}
		}
	}
}

// TestMinerCandidateOrder 职责：验证粗细搜索、回复半扫、禁用点和共采扩展的次序。边界：测试含高纬及接缝。
func TestMinerCandidateOrder(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		points := []veinPoint{
			{item: 1001, p: Position{Latitude: 0, Longitude: -.03}, newMiners: 1},
			{item: 1001, p: Position{Latitude: -.01, Longitude: 2 * math.Pi}},
			{item: 1001, p: Position{Latitude: 1.519, Longitude: 3.4}},
			{item: 1001, p: Position{Latitude: -1.519, Longitude: -3.4}},
			{item: 1002, p: Position{Latitude: .2}},
			{item: 1001, kind: 7, p: Position{Latitude: .3}},
		}
		search := minerSearch{}
		reference := make(map[minerSite]*minerCandidate)
		measure := func(p Position, yaw float64) *minerCandidate {
			if int(math.Abs(p.Longitude*1e5))%5 == 0 {
				return &minerCandidate{ids: []int{0}}
			}
			return nil
		}
		for _, test := range []struct {
			owners uint8
			fine   bool
			take   int
		}{{1, false, 7}, {1, false, 13}, {1, true, 11}, {2, false, 10000}, {2, true, 10000}} {
			collect := func(search iter.Seq[minerPose]) []minerPose {
				var picked []minerPose
				for pose := range search {
					if len(picked) == 2 {
						pose.site.blocked = true
					}
					pose.site = nil
					picked = append(picked, pose)
					if len(picked) == test.take {
						break
					}
				}
				return picked
			}
			got := collect(search.candidates(t.Context(), 1001, points, test.owners, test.fine, reverse, measure))
			want := collect(minerReference(t.Context(), points, test.owners, test.fine, reverse, reference, measure))
			if !slices.Equal(got, want) || len(want) < 7 {
				t.Fatalf("矿位顺序不同，反向=%v 细扫=%v 共采=%d，实际 %d，预期 %d", reverse, test.fine, test.owners, len(got), len(want))
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		for range search.candidates(ctx, 1001, points, 2, false, reverse, measure) {
			t.Fatal("取消后仍报告矿位")
		}
	}
}

// BenchmarkMinerCandidateRescan 职责：对照首轮和重复扫描的候选枚举耗时；使用：隔离几何与映射开销；边界：不计矿物碰撞及输送求路。
func BenchmarkMinerCandidateRescan(b *testing.B) {
	points := make([]veinPoint, 132)
	for i := range points {
		points[i] = veinPoint{item: 1001, p: Position{Latitude: float64(i%12)*.007 - .35, Longitude: float64(i/12)*.009 + 1.2}}
	}
	measure := func(p Position, yaw float64) *minerCandidate {
		if int(p.Longitude*1e5)%17 == 0 {
			return &minerCandidate{ids: []int{0}}
		}
		return nil
	}
	b.Run("reference", func(b *testing.B) {
		cache := make(map[minerSite]*minerCandidate)
		for range minerReference(b.Context(), points, 1, true, false, cache, measure) {
		}
		b.ReportAllocs()
		for b.Loop() {
			for range minerReference(b.Context(), points, 1, true, false, cache, measure) {
			}
		}
	})
	b.Run("cached", func(b *testing.B) {
		var cache minerSearch
		for range cache.candidates(b.Context(), 1001, points, 1, true, false, measure) {
		}
		b.ReportAllocs()
		for b.Loop() {
			for range cache.candidates(b.Context(), 1001, points, 1, true, false, measure) {
			}
		}
	})
	b.Run("reference-first", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			for range minerReference(b.Context(), points, 1, true, false, make(map[minerSite]*minerCandidate), measure) {
			}
		}
	})
	b.Run("cached-first", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var cache minerSearch
			for range cache.candidates(b.Context(), 1001, points, 1, true, false, measure) {
			}
		}
	})
}
