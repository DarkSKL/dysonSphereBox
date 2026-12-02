package build

// 文件职责：验证塔余料口被其他实体带占用时改选独立可达出口。
// 使用：go test ./helper/blueprint/build/core -run TestStationLeftoverOutlet。
// 边界：复用普通塔真实净距和寻路，只构造冲突所需的局部带图。

import (
	"context"
	"testing"

	"DysonSphereBox/helper/blueprint"
)

// TestStationLeftoverOutlet 职责：锁定穿过候选地面出口的独立带，验证能够改选备用；使用：余料回收回归；边界：同坐标不能复用其他物料实体。
func TestStationLeftoverOutlet(t *testing.T) {
	preferred := vector{x: 6}
	alternate := vector{x: 4, y: -3}
	south := &placed{a: vector{x: 6, y: -1}, record: blueprint.Building{ItemID: 2001}}
	crossing := &placed{a: preferred, record: blueprint.Building{ItemID: 2001}}
	north := &placed{a: vector{x: 6, y: 1}, record: blueprint.Building{ItemID: 2001}}
	connect(south, crossing)
	connect(crossing, north)
	existing := []*placed{south, crossing, north}
	b := &builder{policy: &assemblyPolicy{density: densityStandard}, denseSpatial: true}
	ctx := context.Background()
	start, direction := vector{}, vector{x: 1}
	if _, err := b.stationLeftoverPath(ctx, start, []vector{preferred}, existing, nil, direction); err == nil {
		t.Fatal("占用的余料出口通过了核验")
	}
	path, err := b.stationLeftoverPath(ctx, start, []vector{preferred, alternate}, existing, nil, direction)
	if err != nil {
		t.Fatal(err)
	}
	if path[0] != start || path[len(path)-1] != alternate || crossing.output != north {
		t.Fatalf("没有选择独立备用出口，实际路径 %v", path)
	}
}
