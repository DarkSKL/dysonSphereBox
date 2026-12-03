package build

// 文件职责：复核极区液体缓存的主带短接头及两条真实库存支路。
// 使用：将局部旁路投影到回归撞门位置；边界：仅覆盖缓存模块，整厂布线与供电由原始工况回放证明。

import (
	"context"
	"testing"

	"DysonSphereBox/helper/blueprint"
)

// TestTankBufferPolarGateClearance 职责：覆盖极区缩短与拉长的两种缓存门短接头；使用：模式1密铺缓存回归；边界：沿用原生短接头及选择体积检查。
func TestTankBufferPolarGateClearance(t *testing.T) {
	for _, tt := range []struct {
		name           string
		anchor, turn   int
		gateX, gateY   float64
		longitudeScale float64
	}{
		{"stretched-transition", 215, 0, 28.24078, 22, 2.6550973},
		{"compressed-slot", 222, 2, 32.38013, 5, 1.06506498},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.WithValue(context.Background(), denseCollisionKey{}, true)
			b := &builder{policy: &assemblyPolicy{mode: 1, density: densityDense}, setting: Setting{BeltLv: 2}, models: map[int]int16{2002: 36, 2106: 121}}
			buffer := &productionBuffer{item: 1120}
			if err := b.buildTankSideBuffer(buffer); err != nil {
				t.Fatal(err)
			}
			rotatePlacedQuarter(b.all, tt.turn)
			for _, p := range b.all {
				p.a.x *= tt.longitudeScale
				p.b.x *= tt.longitudeScale
			}
			shift(b.all, tt.gateX, tt.gateY, 0)
			records, _, _, err := b.records()
			if err != nil {
				t.Fatal(err)
			}
			encoding := &surfaceEncoding{rootCoordinates: true, plan: &SurfacePlan{GridSegment: 200, AnchorLatitudeGrid: tt.anchor},
				areas: []blueprint.Area{{Index: 0, ParentIndex: -1}}}
			if err := b.alignNativeTankPorts(ctx, encoding, records); err != nil {
				t.Fatal(err)
			}
			for _, check := range []func(context.Context, []blueprint.Building) error{
				encoding.validateBeltBuildingOccupancy, encoding.validateSplitterClearance,
				encoding.validateBeltCrossings, encoding.validateTankBufferPorts,
			} {
				if err := check(ctx, records); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
