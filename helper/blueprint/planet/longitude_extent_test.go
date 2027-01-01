package planet

// 文件职责：核对双端点、跨接缝和平分空隙时的原版拖拽框，与完整排序逐位比较。

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

func sortedLongitudeExtent(objects []Object, step float64) (origin, span float64) {
	angle := func(v float64) float64 {
		v = math.Mod(v, 2*math.Pi)
		if v < 0 {
			v += 2 * math.Pi
		}
		return v
	}
	var ordered []float64
	for _, obj := range objects {
		ordered = append(ordered, angle(obj.First.Longitude), angle(obj.Second.Longitude))
	}
	slices.Sort(ordered)
	next, widest := ordered[0], ordered[0]+2*math.Pi-ordered[len(ordered)-1]
	for i := 1; i < len(ordered); i++ {
		if gap := ordered[i] - ordered[i-1]; gap > widest {
			next, widest = ordered[i], gap
		}
	}
	origin = math.Floor(next/step) * step
	for _, v := range ordered {
		span = max(span, angle(v-origin))
	}
	return origin, span
}

// TestLongitudeExtentUsesWidestGap 保证快捷查找维持整圈排序原有的并列优先级和角度舍入。
func TestLongitudeExtentUsesWidestGap(t *testing.T) {
	check := func(objects []Object) {
		t.Helper()
		for _, step := range []float64{.006283185482, .012566370964, math.Pi, 2 * math.Pi} {
			a, b := longitudeExtent(objects, step)
			c, d := sortedLongitudeExtent(objects, step)
			if math.Float64bits(a) != math.Float64bits(c) || math.Float64bits(b) != math.Float64bits(d) {
				t.Fatalf("经区范围不同：得到 %g / %g，期望 %g / %g", a, b, c, d)
			}
		}
	}
	for _, angles := range [][]float64{
		{math.Copysign(0, -1), 0, 0, math.Pi}, {2 * math.Pi, -2 * math.Pi, 0},
		{math.Pi / 2, -math.Pi / 2}, {math.Pi / 2, math.Pi, -math.Pi / 2, 0},
		{-1e-20, math.Nextafter(math.Pi, 0), math.Pi}, {5, 6, .1, -.001},
	} {
		objects := make([]Object, len(angles))
		for i, v := range angles {
			objects[i].First.Longitude, objects[i].Second.Longitude = v, angles[(i+1)%len(angles)]
		}
		check(objects)
	}
	r := rand.New(rand.NewPCG(24, 6000))
	for trial := 0; trial < 600; trial++ {
		base, width := (r.Float64()-.5)*20, r.Float64()*8
		objects := make([]Object, 1+r.IntN(100))
		for i := range objects {
			obj := &objects[i]
			obj.First.Longitude = base + r.Float64()*width
			obj.Second = obj.First
			if i%3 == 0 {
				obj.Second.Longitude += .13 * r.Float64()
			}
		}
		check(objects)
	}
}
