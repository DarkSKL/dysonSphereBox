package build

// 文件职责：对照锚点排序、地表重投影、见证和取消行为。
// 使用：覆盖自动及显式锚点、稀疏建筑编号和普通塔场碰撞。边界：不以耗时或采样次数代替正确性断言。

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/placement"
)

// TestSurfaceAnchorOrderByDistance 职责：以全范围排序为独立基准核对枚举。使用：比较首项和所有回退项。边界：禁止扩展时即使首项不合格，也不能偷换候选。
func TestSurfaceAnchorOrderByDistance(t *testing.T) {
	const segment = 200
	const limit = segment * 5 / 4
	for _, mode := range []string{"autoTropic", "explicitTropic", ""} {
		for _, origin := range []int{-751, -254, -250, -90, 0, 127, 250, 256, 751} {
			focus := origin
			if mode == "autoTropic" {
				focus = 0
			}
			var order []int
			for i := -limit; i <= limit; i++ {
				if absInt(i-focus) <= 2*limit {
					order = append(order, i)
				}
			}
			slices.SortFunc(order, func(a, b int) int { return cmp.Or(cmp.Compare(absInt(a-focus), absInt(b-focus)), cmp.Compare(a, b)) })
			for _, expand := range []bool{false, true} {
				for _, size := range [][2]int{{1, 1}, {128, 16}, {777, 50}, {1001, 1}} {
					var want []int
					for i, n := range order {
						if i > 0 && mode == "explicitTropic" && !expand {
							break
						}
						if candidateFitsRing(n, 0, size[1]-1, size[0], segment) {
							want = append(want, n)
						}
					}
					if got := surfaceAnchorCandidates(mode, segment, origin, expand, size[0], size[1]); !slices.Equal(got, want) {
						t.Fatalf("模式 %q 原点 %d 扩展 %v 尺寸 %v，得到 %v，期望 %v", mode, origin, expand, size, got, want)
					}
				}
			}
		}
	}
}

// TestSurfaceAnchorScanScope 职责：验证固定拓扑与逐纬度可变位置分离。使用：切换纬圈并嵌套只读检查。边界：复用同长度的另一组记录不能覆盖外层快照。
func TestSurfaceAnchorScanScope(t *testing.T) {
	e := &surfaceEncoding{areas: []blueprint.Area{{ParentIndex: -1, AreaSegments: 200}}, plan: &SurfacePlan{GridSegment: 200}}
	records := []blueprint.Building{{Index: 9, ItemID: 2001, ModelIndex: 35, OutputObjIdx: 40}, {Index: 40, ItemID: 2001, ModelIndex: 35, LocalOffset: blueprint.Point{X: 1}, OutputObjIdx: -1}}
	var scan surfaceAnchorScan
	var links *surfaceRecordLinks
	for _, latitude := range []int{-40, 0, 31, -40} {
		e.reanchorSurfaceEncoding(latitude)
		expected, err := e.surfaceWorldPositionsFor(records, false)
		if err != nil {
			t.Fatal(err)
		}
		done, err := scan.begin(e, records)
		if err != nil {
			t.Fatal(err)
		}
		outer := e.positionSnapshot
		got := e.recordLinks(records)
		if !slices.Equal(outer.first, expected) || got.incoming[1] != 9 || links != nil && links != got {
			t.Fatal("复用了上一纬度位置或丢失真实拓扑")
		}
		links = got
		other := slices.Clone(records)
		other[0].Index = 8
		endNested, err := scan.begin(e, other)
		if err != nil {
			t.Fatal(err)
		}
		if e.recordLinks(other).incoming[1] != 8 || e.positionSnapshot == outer {
			t.Fatal("嵌套记录复用了外层拓扑")
		}
		endNested()
		if e.positionSnapshot != outer {
			t.Fatal("未恢复外层快照")
		}
		done()
		if e.positionSnapshot != nil {
			t.Fatal("扫描结束仍持有位置")
		}
	}
}

// TestAnchorCollisionWitnessAndCancellation 职责：验证碰撞见证来自首个有效冲突。使用：同主多盒、稀疏编号、取消和到期请求。边界：不完整见证与中断不能充当跳过依据。
func TestAnchorCollisionWitnessAndCancellation(t *testing.T) {
	shape := placement.Box{HalfSize: placement.Vector{1, 1, 1}, Axes: [3]placement.Vector{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}}
	boxes := []placement.OwnedBox{{Owner: 5, Geometry: shape}, {Owner: 5, Geometry: shape}, {Owner: 9, Geometry: shape}, {Owner: 7, Geometry: shape}}
	pair := [2]int{-1, -1}
	err := checkInserterBoxPair(t.Context(), boxes, &pair)
	var failure *blueprint.Error
	if !errors.As(err, &failure) || failure.Code != "GEN_E_COLLISION" || pair != [2]int{5, 9} || failure.Message != "分拣器动态建造盒冲突：建筑 5 与建筑 9" {
		t.Fatalf("冲突 %v，错误 %v", pair, err)
	}
	records := []blueprint.Building{{Index: 5, InputObjIdx: 30, OutputObjIdx: 40}, {Index: 7}, {Index: 9, InputObjIdx: 40, OutputObjIdx: 50}, {Index: 30}, {Index: 40}, {Index: 50}}
	if w := stationAnchorInserterWitness(records, pair[0], pair[1]); len(w) != 5 || w[1].Index != 9 {
		t.Fatalf("见证不完整 %v", w)
	}
	if stationAnchorInserterWitness(records[:5], 5, 9) != nil {
		t.Fatal("缺失直接连接仍提取了见证")
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	expired, end := context.WithDeadline(t.Context(), time.Unix(0, 0))
	defer end()
	for _, ctx := range []context.Context{cancelled, expired} {
		pair = [2]int{-1, -1}
		err := checkInserterBoxPair(ctx, boxes, &pair)
		if !errors.As(err, &failure) || failure.Code != "GEN_E_TIMEOUT" || pair != [2]int{-1, -1} {
			t.Fatalf("中断后仍发布冲突 %v %v", pair, err)
		}
		for _, station := range []bool{false, true} {
			e := &surfaceEncoding{areas: []blueprint.Area{{ParentIndex: -1}}, anchorCandidates: []int{1, 2, 3}, plan: &SurfacePlan{GridSegment: 200}}
			err = e.validateAnchorSequence(ctx, records, station)
			if !errors.As(err, &failure) || failure.Code != "GEN_E_TIMEOUT" || failure.Message != "锚点预检已取消或超时" || e.plan.AnchorLatitudeGrid != 0 || e.positionSnapshot != nil {
				t.Fatalf("锚点中断 %v", err)
			}
		}
	}
}
