package build

import (
	"math"
	"slices"
	"testing"

	"DysonSphereBox/helper/blueprint"
)

func awPublicSnapshotInput() (*surfaceEncoding, []blueprint.Building) {
	encoding := &surfaceEncoding{
		plan: &SurfacePlan{GridSegment: 200, PrimaryAreaIndex: 0, AnchorLatitudeGrid: 37},
		areas: []blueprint.Area{
			{Index: 0, ParentIndex: -1, AreaSegments: 200},
			{Index: 1, ParentIndex: 0, TropicAnchor: 7, AnchorLocalOffsetX: 2, AnchorLocalOffsetY: 19},
		},
	}
	records := []blueprint.Building{
		{AreaIndex: 0, LocalOffset: blueprint.Point{X: 1, Y: 2}, LocalOffset2: blueprint.Point{X: 5, Y: 3, Z: .25}},
		{AreaIndex: 1, LocalOffset: blueprint.Point{X: 3.5, Y: -1}, LocalOffset2: blueprint.Point{X: -2, Y: 4, Z: 1}},
	}
	return encoding, records
}

func awPublicSamePositions(a, b []vector) bool {
	return slices.EqualFunc(a, b, func(a, b vector) bool {
		return math.Float64bits(a.x) == math.Float64bits(b.x) &&
			math.Float64bits(a.y) == math.Float64bits(b.y) &&
			math.Float64bits(a.z) == math.Float64bits(b.z)
	})
}

func awPublicCheckPositions(t *testing.T, encoding *surfaceEncoding, records []blueprint.Building, secondary bool) []vector {
	t.Helper()
	want, err := encoding.surfaceWorldPositionsFor(records, secondary)
	if err != nil {
		t.Fatal(err)
	}
	project := encoding.surfaceWorldPositions
	if secondary {
		project = encoding.surfaceSecondPositions
	}
	got, err := project(records)
	if err != nil || !awPublicSamePositions(got, want) {
		t.Fatalf("第二端=%t：得到 %v, %v；需要 %v", secondary, got, err, want)
	}
	return got
}

func TestAWPublicPositionSnapshotEndpointsAndRelease(t *testing.T) {
	encoding, records := awPublicSnapshotInput()
	restore, err := encoding.beginPositionSnapshot(records)
	if err != nil {
		t.Fatal(err)
	}
	outer := encoding.positionSnapshot
	first := awPublicCheckPositions(t, encoding, records, false)
	second := awPublicCheckPositions(t, encoding, records, true)
	if awPublicSamePositions(first, second) {
		t.Fatal("测试数据的两个端点必须不同")
	}
	if again := awPublicCheckPositions(t, encoding, records, true); &again[0] != &second[0] {
		t.Fatal("同一只读阶段的第二端未复用")
	}
	same, err := encoding.beginPositionSnapshot(records)
	if err != nil {
		t.Fatal(err)
	}
	same()
	if encoding.positionSnapshot != outer {
		t.Fatal("同一记录的嵌套阶段必须保留外层快照")
	}
	short := records[:1]
	if got := awPublicCheckPositions(t, encoding, short, false); &got[0] == &first[0] {
		t.Fatal("同一首地址但不同长度不能共享快照")
	}
	other := slices.Clone(records)
	other[1].LocalOffset.X += 10
	nested, err := encoding.beginPositionSnapshot(other)
	if err != nil {
		t.Fatal(err)
	}
	awPublicCheckPositions(t, encoding, other, false)
	nested()
	if encoding.positionSnapshot != outer {
		t.Fatal("退出不同记录的嵌套阶段必须恢复外层快照")
	}
	restore()
	if encoding.positionSnapshot != nil {
		t.Fatal("退出外层只读阶段必须释放快照")
	}
	// 锚点只能在只读阶段退出后修改，并以同一份记录重建。
	encoding.plan.AnchorLatitudeGrid = -51
	restore, err = encoding.beginPositionSnapshot(records)
	if err != nil {
		t.Fatal(err)
	}
	defer restore()
	if awPublicSamePositions(first, awPublicCheckPositions(t, encoding, records, false)) ||
		awPublicSamePositions(second, awPublicCheckPositions(t, encoding, records, true)) {
		t.Fatal("新锚点不能复用旧端点")
	}
}

func TestAWPublicPositionSnapshotPreservesProjectionErrors(t *testing.T) {
	encoding, records := awPublicSnapshotInput()
	records[1].LocalOffset2.X = float32(math.Inf(1))
	restore, err := encoding.beginPositionSnapshot(records)
	if err != nil {
		t.Fatal(err)
	}
	defer restore()
	outer := encoding.positionSnapshot
	_, wantSecond := encoding.surfaceWorldPositionsFor(records, true)
	got, err := encoding.surfaceSecondPositions(records)
	if got != nil || err == nil || wantSecond == nil || err.Error() != wantSecond.Error() || outer.second != nil {
		t.Fatalf("第二端失败结果不应发布：%v, %v；需要 %v", got, err, wantSecond)
	}
	awPublicCheckPositions(t, encoding, records, false)
	bad := slices.Clone(records)
	bad[0].AreaIndex = -1
	_, wantFirst := encoding.surfaceWorldPositionsFor(bad, false)
	releaseBad, err := encoding.beginPositionSnapshot(bad)
	if releaseBad != nil || err == nil || wantFirst == nil || err.Error() != wantFirst.Error() || encoding.positionSnapshot != outer {
		t.Fatalf("首端失败不应替换已发布的外层快照：%v；需要 %v", err, wantFirst)
	}
}

func TestAWPublicPositionSnapshotLazyEndpoints(t *testing.T) {
	encoding, records := awPublicSnapshotInput()
	// 整星终检起步只登记记录身份，由第一个需用相应端点的规则触发投影。
	snapshot := &surfacePositionSnapshot{firstRecord: &records[0], count: len(records)}
	encoding.positionSnapshot = snapshot
	for _, secondary := range []bool{true, false} {
		points := awPublicCheckPositions(t, encoding, records, secondary)
		again := awPublicCheckPositions(t, encoding, records, secondary)
		if &points[0] != &again[0] {
			t.Fatalf("第二端=%t：懒投影未发布到只读快照", secondary)
		}
	}
}
