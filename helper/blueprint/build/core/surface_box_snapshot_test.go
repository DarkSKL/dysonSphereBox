package build

// 文件职责：核查同一锚点的静态盒复用和下一锚点的完全重建。
// 使用：对照每次独立重建的带占用检查。边界：非连续编号不允许把建筑编号当成切片下标。

import (
	"fmt"
	"testing"

	"DysonSphereBox/helper/blueprint"
)

// TestStaticBoxesSnapshotLifetime 职责：验证只读阶段内静态盒的使用范围。使用：顺序与稀疏编号、重叠与分离交替。边界：恢复后清除快照，再次测量不得沿用旧坐标。
func TestStaticBoxesSnapshotLifetime(t *testing.T) {
	e := newPlanarRuleEncoding()
	rs := []blueprint.Building{
		{Index: 0, ItemID: 2201, ModelIndex: 44, InputObjIdx: -1, OutputObjIdx: -1},
		{Index: 1, ItemID: 2001, ModelIndex: 35, InputObjIdx: -1, OutputObjIdx: -1},
	}
	var buf surfaceRangeBuffers
	for _, owner := range []int32{0, 51, 0} {
		rs[0].Index = owner
		for _, x := range []float32{0, 15, -12, 0} {
			rs[0].LocalOffset.X = x
			restore, err := e.beginRangePositions(rs, &buf)
			if err != nil {
				t.Fatal(err)
			}
			if err = e.validateStaticColliders(t.Context(), rs); err != nil {
				t.Fatal(err)
			}
			if (len(e.positionSnapshot.staticBoxes) > 0) != (owner == 0) {
				t.Fatal("静态编号未核实就复用了盒，或顺序记录未命中")
			}
			got := e.validateBeltBuildingOccupancy(t.Context(), rs)
			restore()
			if e.positionSnapshot != nil {
				t.Fatal("快照未释放")
			}
			want := e.validateBeltBuildingOccupancy(t.Context(), rs)
			if fmt.Sprint(got) != fmt.Sprint(want) || (got != nil) != (x == 0) {
				t.Fatalf("编号 %d，位置 %v，独立重建 %v，快照 %v", owner, x, want, got)
			}
		}
	}
}
