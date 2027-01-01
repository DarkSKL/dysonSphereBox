package build

import (
	"slices"
	"testing"

	"DysonSphereBox/helper/blueprint"
)

// TestPlanetBeltConflictRechecksShape 用储液罐和两侧真实带邻居核对新纬度、改接端点和已移开的建筑。
func TestPlanetBeltConflictRechecksShape(t *testing.T) {
	records := []blueprint.Building{
		{Index: 0, ItemID: 2001, ModelIndex: 35, InputObjIdx: -1, OutputObjIdx: 1},
		{Index: 1, ItemID: 2001, ModelIndex: 35, InputObjIdx: -1, OutputObjIdx: -1, LocalOffset: blueprint.Point{X: 7}},
		{Index: 2, ItemID: 2001, ModelIndex: 35, InputObjIdx: -1, OutputObjIdx: 0, LocalOffset: blueprint.Point{X: -7}},
		{Index: 3, ItemID: 2106, ModelIndex: 121, InputObjIdx: -1, OutputObjIdx: -1},
	}
	encoding := &surfaceEncoding{areas: []blueprint.Area{{Index: 0, ParentIndex: -1, AreaSegments: 200}},
		plan: &SurfacePlan{GridSegment: 200}}
	var witness PlanetBeltConflict
	collect := WithPlanetBeltConflict(t.Context(), &witness)
	if err := encoding.validateBeltBuildingOccupancy(collect, records); err == nil || !witness.through || witness.input != 2 {
		t.Fatalf("没有取得含回填入带的三维撞对：%+v / %v", witness, err)
	}
	for _, row := range []int{-45, 0, 35} {
		encoding.plan.AnchorLatitudeGrid = row
		ordinary := encoding.validateBeltBuildingOccupancy(t.Context(), records)
		fast := witness.recheck(encoding, records)
		if ordinary == nil || fast == nil || ordinary.Error() != fast.Error() {
			t.Fatalf("纬格 %d 的碰撞复核不符：%v / %v", row, ordinary, fast)
		}
	}
	moved := slices.Clone(records)
	moved[3].LocalOffset.X = 25
	if err := witness.recheck(encoding, moved); err != nil || encoding.validateBeltBuildingOccupancy(t.Context(), moved) != nil {
		t.Fatalf("已离开罐体的传送带仍被判冲突：%v", err)
	}
	linked := slices.Clone(records)
	linked[1].OutputObjIdx = 3
	if err := witness.recheck(encoding, linked); err != nil {
		t.Fatalf("重新接入罐体后沿用了旧连接关系：%v", err)
	}
	for _, item := range []int16{2020, 2030, 2201, 2313} {
		var special PlanetBeltConflict
		changed := slices.Clone(records)
		changed[3].ItemID = item
		special.remember(changed, 0, 3, 2, 1, 2, true)
		if len(special.topology) > 0 {
			t.Fatalf("物品 %d 需要独立位置或移杆检查", item)
		}
	}
}
