package planet

import (
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/placement"
)

func TestNativeFactoryPadsUseLocalOffsetAndDryGround(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	object := Object{Building: blueprint.Building{ItemID: 2302, ModelIndex: 62, Yaw: 90}, First: Position{}, Second: Position{}}
	count := 0
	req := Request{Foundation: "none", groundPad: func(p Position) bool { count++; return true }}
	if req.terrainConflict([]Object{object}, catalog) || count != 4 {
		t.Fatalf("预期四脚均通过，实际检测%d", count)
	}
	req.groundPad = func(p Position) bool { return !(p.Longitude > 0 && p.Latitude < 0) }
	if !req.terrainConflict([]Object{object}, catalog) {
		t.Fatal("无液面不等于有支承")
	}
	req.Foundation = "construction"
	if req.terrainConflict([]Object{object}, catalog) {
		t.Fatal("本新增挡板仅覆盖未规划铺地的路径")
	}
}
