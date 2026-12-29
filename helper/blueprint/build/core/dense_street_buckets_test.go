package build

// 文件职责：对照整段重建的节点索引，验证街道接续试摆只写入已验收的固定段。
// 使用：核心回归测试。边界：不复用任何货点绑定、碰撞结论或失败的活动段。

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"DysonSphereBox/helper/blueprint"
)

// TestStreetAppendOnlyBuckets 职责：确认增量登记与按原顺序每次重建一致。
// 使用：分批登记正负坐标、不同高度和非带节点。边界：未登记的活动节点可以移动，固定段的次序和位置不变。
func TestStreetAppendOnlyBuckets(t *testing.T) {
	var all []*placed
	cells := make(denseStreetNodeIndex)
	for group := 0; group < 10; group++ {
		start := len(all)
		for i := 0; i < 12; i++ {
			item := int16(2001)
			if i%5 == 1 {
				item = 2302
			}
			all = append(all, &placed{record: blueprint.Building{ItemID: item}, a: vector{x: float64(i-6) * .75, y: float64(group-4) * .5, z: float64(i % 3)}})
		}
		want := make(denseStreetNodeIndex)
		for _, p := range all[:start] {
			if !surfaceIsBelt(p.record.ItemID) {
				continue
			}
			point := denseStreetNodeWorld(p)
			cell := denseStreetNodeCell(point)
			want[cell] = append(want[cell], point)
		}
		if !reflect.DeepEqual(cells, want) {
			t.Fatalf("登记第 %d 段前与全量索引不一致", group)
		}
		if group > 0 {
			saved := all[start].a
			all[start].a = all[0].a
			if err := cells.checkSeparation(all[start:]); err == nil {
				t.Fatal("漏报两段同高重叠")
			}
			all[start].a = saved
			if err := cells.checkSeparation(all[start:]); err != nil {
				t.Fatal(err)
			}
		}
		cells.register(all[start:])
	}
}

// TestStreetRetryChecksFreshRecords 职责：核对编号失败和被取消的试摆不会影响下一次。
// 使用：复用同一份局部缓冲，比较新建缓冲下的返回。边界：错误信息和成功都必须一致。
func TestStreetRetryChecksFreshRecords(t *testing.T) {
	belt := func(x float64) *placed {
		return &placed{record: blueprint.Building{ItemID: 2001, ModelIndex: 35, InputObjIdx: -1, OutputObjIdx: -1}, a: vector{x: x}, b: vector{x: x}}
	}
	a, b := belt(0), belt(1)
	var shared contourMeasurement
	canceled, stop := context.WithCancel(context.Background())
	stop()
	expired, end := context.WithDeadline(context.Background(), time.Unix(0, 0))
	defer end()
	for _, interrupted := range []context.Context{canceled, expired} {
		for i, all := range [][]*placed{{a, a}, {nil}, {a, b}, {a}, {a, b}, {a, nil, b}, {a, b}} {
			c := context.Background()
			if i == 2 {
				c = interrupted
			}
			work := builder{all: all}
			got := work.validateDenseStreetCore(c, &shared)
			want := work.validateDenseStreetCore(c, &contourMeasurement{})
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Fatalf("中断=%v 第 %d 次重试不同: %v / %v", interrupted.Err(), i, got, want)
			}
			if i == 2 && got == nil {
				t.Fatal("取消后仍成功")
			}
			if i == 6 && got != nil {
				t.Fatal(got)
			}
		}
	}
}
