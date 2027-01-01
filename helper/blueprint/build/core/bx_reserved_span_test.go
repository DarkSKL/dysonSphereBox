package build

import "testing"

func TestBXReservedSpansMatchOriginal(t *testing.T) {
	for _, test := range []struct {
		name  string
		frame *densePolarFrame
	}{
		{name: "平面"},
		{name: "球面", frame: &densePolarFrame{start: 90, segments: 160, latitudeStep: .006283185, longitudeStep: .007853982}},
	} {
		t.Run(test.name, func(t *testing.T) {
			index := &denseRoutePortIndex{polarFrame: test.frame}
			env := &transportEnvironment{densePorts: index}
			owner, other := &placed{}, &placed{}

			type reservation struct {
				shape packingShape
				owner *placed
			}
			var original []reservation
			register := func(first, second vector, owner *placed) {
				env.reserveTransportSpan(first, second, owner)
				original = append(original, reservation{beltPackingShape(index.world(first), index.world(second)), owner})
			}
			// 首条覆盖单桶。后续追加跨桶负坐标、斜向、高架和退化成球的段。
			register(vector{x: 1, y: 1}, vector{x: 1.1, y: 1}, owner)
			check := func(first, second vector, from, to *placed) {
				shape := beltPackingShape(index.world(first), index.world(second))
				want := true
				for i := range original {
					reserved := &original[i]
					if reserved.owner != from && reserved.owner != to && packingShapesConflict(&shape, &reserved.shape) {
						want = false
						break
					}
				}
				if got := env.reservedSpanClear(first, second, from, to); got != want {
					t.Fatalf("预约判定不同：%v -> %v owners %p/%p，得到 %t，需要 %t", first, second, from, to, got, want)
				}
			}
			check(vector{x: 1, y: 1}, vector{x: 1.1, y: 1}, nil, nil)
			far := vector{x: -7, y: 3, z: 2}
			if !env.reservedSpanClear(far, far, nil, nil) {
				t.Fatal("追加前的远处路径应通过")
			}
			register(far, far, other)
			if env.reservedSpanClear(far, far, nil, nil) || !env.reservedSpanClear(far, far, nil, other) {
				t.Fatal("追加后应拦截外来路线并允许预约所有者")
			}
			register(vector{x: -4, y: 1}, vector{x: 4, y: 1}, other)
			register(vector{x: -2, y: 0, z: .4}, vector{x: 3, y: 3, z: 1}, owner)
			for x := -9.0; x <= 9; x += .25 {
				for y := -2.0; y <= 5; y += .5 {
					for _, z := range []float64{0, .25, .5, 1, 2, 4} {
						first, second := vector{x, y, z}, vector{x + .75, y - .5, z + .25}
						check(first, second, nil, nil)
						check(second, first, owner, nil)
						check(first, second, nil, other)
					}
				}
			}
		})
	}
}
