package build

import (
	"math"
	"math/rand"
	"testing"

	"DysonSphereBox/helper/blueprint/build/placement"
)

// originalSegmentAxisGap 保留优化前的逐轴表达式。
func originalSegmentAxisGap(origin, end, half float64) float64 {
	return math.Max(0, math.Max(math.Min(origin, end)-half, -math.Max(origin, end)-half))
}

func originalCollisionSegmentWithinRadius(box placement.Box, first, second placement.Vector, radiusSquared float64) bool {
	relative, displacement := first.Sub(box.Center), second.Sub(first)
	lowerBound := 0.
	for axis, basis := range box.Axes {
		origin := relative.Dot(basis)
		end := origin + displacement.Dot(basis)
		gap := originalSegmentAxisGap(origin, end, box.HalfSize[axis])
		lowerBound += gap * gap
		if lowerBound > radiusSquared+1e-8*(1+lowerBound) {
			return false
		}
	}
	return box.SegmentDistanceSquared(first, second) < radiusSquared
}

func TestBZCollisionSegmentAxisGapMatchesOriginal(t *testing.T) {
	values := []float64{
		math.Inf(-1), -math.MaxFloat64, -1, -math.SmallestNonzeroFloat64,
		math.Copysign(0, -1), 0, math.SmallestNonzeroFloat64, 1,
		math.Nextafter(1, math.Inf(1)), math.MaxFloat64, math.Inf(1), math.NaN(),
	}
	for _, first := range values {
		for _, second := range values {
			for _, half := range values {
				want := originalSegmentAxisGap(first, second, half)
				got := collisionSegmentAxisGap(first, second, half)
				if math.Float64bits(got) != math.Float64bits(want) && !(math.IsNaN(got) && math.IsNaN(want)) {
					t.Fatalf("区间 (%g,%g)、半宽 %g 的间隙 %g，原规则为 %g", first, second, half, got, want)
				}
			}
		}
	}
}

func TestBZCollisionSegmentRadiusMatchesOriginal(t *testing.T) {
	check := func(box placement.Box, first, second placement.Vector, r2 float64) {
		t.Helper()
		want := originalCollisionSegmentWithinRadius(box, first, second, r2)
		if got := collisionSegmentWithinRadius(box, first, second, r2); got != want {
			t.Fatalf("box=%+v segment=(%v,%v) r²=%g: %t，希望 %t", box, first, second, r2, got, want)
		}
	}
	identity := [3]placement.Vector{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}
	unit := placement.Box{Axes: identity, HalfSize: placement.Vector{1, 1, 1}}
	nearEdge := math.Nextafter(1, math.Inf(1))
	for _, y := range []float64{-2, -nearEdge, -1, 0, 1, nearEdge, 2, math.Inf(1), math.NaN()} {
		for _, r2 := range []float64{math.Inf(-1), -1, 0, 1e-32, math.Nextafter(1, 0), 1, math.Nextafter(1, 2), math.Inf(1), math.NaN()} {
			a, b := placement.Vector{-4, y, 0}, placement.Vector{4, y, 0}
			check(unit, a, b, r2)
			check(unit, b, a, r2)
			check(unit, a, a, r2)
		}
	}
	random := rand.New(rand.NewSource(799315))
	vector := func(scale float64) placement.Vector {
		return placement.Vector{scale * (2*random.Float64() - 1), scale * (2*random.Float64() - 1), scale * (2*random.Float64() - 1)}
	}
	for i := 0; i < 4096; i++ {
		angle := 2 * math.Pi * random.Float64()
		s, c := math.Sincos(angle)
		box := placement.Box{Center: vector(200), Axes: [3]placement.Vector{{c, s, 0}, {-s, c, 0}, {0, 0, 1}},
			HalfSize: placement.Vector{random.Float64()*5 + .01, random.Float64()*5 + .01, random.Float64()*5 + .01}}
		a, b := box.Center.Add(vector(10)), box.Center.Add(vector(10))
		// 供电候选已知整体包围盒。预筛不能漏掉穿盒线段、端点相交或原版阈值附近的冲突。
		low, high := nativeStaticConstructionClearance(2201, box).Bounds()
		for _, radius := range []float64{.25, .35} {
			o := connectedPowerObstacle{first: a, second: b, radius: radius}
			if o.segmentOutside(low, high) && box.SegmentDistanceSquared(a, b) < radius*radius {
				t.Fatalf("电塔粗筛漏掉线段碰撞 box=%+v segment=(%v,%v) r=%g", box, a, b, radius)
			}
		}
		exact := box.SegmentDistanceSquared(a, b)
		for _, r2 := range []float64{random.Float64() * 16, exact, math.Nextafter(exact, 0), math.Nextafter(exact, math.Inf(1)), exact + 1e-8*(1+exact)} {
			check(box, a, b, r2)
		}
	}
}
