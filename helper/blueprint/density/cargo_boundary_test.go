package density

// 文件职责：锁定货物采样的几何边界。使用：量化精度迁移后的独立回归。边界：坐标仍按游戏浮点几何计算。
import (
	"errors"
	"math"
	"testing"

	"DysonSphereBox/helper/blueprint"
)

// TestCargoGeometryBoundary 职责：检验孤立带保护区、贴面高度和距离上界。使用：覆盖边界等号及退一浮点单位的拒绝。边界：物料精度不参与坐标采样。
func TestCargoGeometryBoundary(t *testing.T) {
	belt := blueprint.Building{Index: 3, ItemID: 2001, ModelIndex: 35, InputObjIdx: -1, OutputObjIdx: -1}
	sampler, err := NewCargoSampler([]blueprint.Building{belt}, []CargoPoint{{200, 0, 0}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := sampler.PointAt(3, 0)
	if err != nil || p != (CargoPoint{200.15, 0, 0}) {
		t.Fatalf("采样中心 %v %v", p, err)
	}
	for _, offset := range []int{-1, 1, 128} {
		if _, err := sampler.PointAt(3, offset); !errors.Is(err, ErrCargoRange) {
			t.Fatalf("受保护偏移 %d: %v", offset, err)
		}
	}
	target := p
	target[1] = 1
	if _, err := sampler.Nearest([]int32{3}, target, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := sampler.Nearest([]int32{3}, target, math.Nextafter(1, 0)); !errors.Is(err, ErrCargoDistance) {
		t.Fatal("距离越界未拒绝", err)
	}
	if _, err := NewCargoSampler([]blueprint.Building{belt}, []CargoPoint{{0, 0, 0}}); !errors.Is(err, ErrCargoGeometry) {
		t.Fatal("原点不能构成球面径向", err)
	}
}
