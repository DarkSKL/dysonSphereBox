package geometry

import (
	"math"
	"testing"
)

// TestSurfaceProjection32 对照球心单点映射，覆盖缓存槽替换、正负零、纬界和非法坐标的拒绝。
func TestSurfaceProjection32(t *testing.T) {
	var batch SurfaceProjection32
	check := func(lon, lat Radians, height HeightLayers) {
		t.Helper()
		point := SurfacePosition{Frame: PlanetWorldFrame(), Latitude: lat, Longitude: lon, Height: height}
		want, wantErr := SurfaceToWorld32(point)
		got, gotErr := batch.World32(lon, lat, height)
		if wantErr != nil || gotErr != nil {
			if wantErr == nil || gotErr == nil || gotErr.Error() != wantErr.Error() {
				t.Fatalf("经纬 %v/%v 高 %v 的错误不同：%v / %v", lon, lat, height, gotErr, wantErr)
			}
			return
		}
		if got.Frame != want.Frame || math.Float64bits(float64(got.X)) != math.Float64bits(float64(want.X)) ||
			math.Float64bits(float64(got.Y)) != math.Float64bits(float64(want.Y)) || math.Float64bits(float64(got.Z)) != math.Float64bits(float64(want.Z)) {
			t.Fatalf("经纬 %v/%v 高 %v 的世界端点不同：%+v / %+v", lon, lat, height, got, want)
		}
	}
	for row := -249; row <= 249; row++ {
		lat := Radians(float32(row) * float32(math.Pi/500))
		for column := 0; column < 64; column++ {
			check(Radians(float32(column)*float32(math.Pi/50)), lat, HeightLayers(column%5))
		}
	}
	negativeZero := Radians(math.Copysign(0, -1))
	check(negativeZero, 0, 0)
	check(0, negativeZero, 0)
	check(negativeZero, negativeZero, 0)
	check(0, math.Pi, 0)
	check(Radians(math.Inf(1)), 0, 0)
	check(0, 0, HeightLayers(math.NaN()))
	check(0, 0, -200)
}
