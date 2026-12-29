package build

// 文件职责：核对临时编号、汇入槽、宿主方向与街道结论的复用；使用：局部构造回归；边界：不替代真实候选的独立全图终检。

import (
	"context"
	"errors"
	"math"
	"reflect"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/candidates"
)

// TestBeltInputSlotTransaction 职责：核对乱序编号、设施预占及失败回滚；使用：终编写槽前；边界：分拣器的自动槽不得被当作带输入。
func TestBeltInputSlotTransaction(t *testing.T) {
	records := []blueprint.Building{
		{ItemID: 2001, Index: 90, OutputObjIdx: 8, InputObjIdx: -1, OutputToSlot: -1},
		{ItemID: 2002, Index: 8, InputObjIdx: 14, InputToSlot: 1, OutputObjIdx: -1},
		{ItemID: 2103, Index: 14, OutputObjIdx: 8, OutputToSlot: 1},
		{ItemID: 2003, Index: 200, OutputObjIdx: 8, InputObjIdx: -1, OutputToSlot: -1},
		{ItemID: 2011, Index: 19, OutputObjIdx: 8, OutputToSlot: -1},
		{ItemID: 2002, Index: 310, OutputObjIdx: 8, InputObjIdx: -1},
	}
	before := append([]blueprint.Building(nil), records...)
	if err := assignBeltInputSlots(records); err == nil || !reflect.DeepEqual(before, records) {
		t.Fatalf("第四路输入必须原样拒绝 %v", err)
	}
	if err := assignBeltInputSlots(records[:5]); err != nil {
		t.Fatal(err)
	}
	if records[0].OutputToSlot != 2 || records[3].OutputToSlot != 3 || records[4].OutputToSlot != -1 {
		t.Fatal("设施主槽或自动槽被覆盖")
	}
	records[1].InputToSlot = 3
	if err := assignBeltInputSlots(records[:5]); err == nil {
		t.Fatal("设施入带的非法槽未被拒绝")
	}
}

// TestIndexedFlowMonitorHosts 职责：核对多区域同点与唯一有向宿主；使用：预览及正式记录统一调整；边界：缺失、多宿主、无方向均拒绝。
func TestIndexedFlowMonitorHosts(t *testing.T) {
	b := &builder{}
	records := []blueprint.Building{
		{ItemID: 2030, Index: 48, AreaIndex: 0},
		{ItemID: 2001, Index: 100, OutputObjIdx: 92, AreaIndex: 0},
		{ItemID: 2001, Index: 92, OutputObjIdx: -1, LocalOffset: blueprint.Point{X: 1}},
		{ItemID: 2001, Index: 9, AreaIndex: 1, OutputObjIdx: -1},
	}
	// 本测试只核验按区匹配和方向，预置两区已经各自投影的世界位置。
	align := func() error {
		encoding := newPlanarRuleEncoding()
		encoding.positionSnapshot = &surfacePositionSnapshot{firstRecord: &records[0], count: len(records), first: []vector{{}, {}, {x: 1}, {x: 10}}}
		return b.alignFlowMonitorDirections(context.Background(), encoding, records, false)
	}
	if err := align(); err != nil {
		t.Fatal(err)
	}
	if math.Abs(float64(records[0].Yaw)-90) > .001 || records[0].Yaw != records[1].Yaw {
		t.Fatalf("方向错误 %g", records[0].Yaw)
	}
	records[3].AreaIndex = 0
	if align() == nil {
		t.Fatal("同区同点双宿主未被拒绝")
	}
	records[3].AreaIndex = 1
	records[1].OutputObjIdx = -1
	if align() == nil {
		t.Fatal("没有上游和下游的宿主未被拒绝")
	}
	records[1].AreaIndex = 1
	if align() == nil {
		t.Fatal("不应借用另一区域的宿主")
	}
}

// TestStreetTrialIsolation 职责：核对同一物理输入的确定结论可复用；使用：重复接缝试探；边界：超时与其它错误不缓存，调用方只能改动自己的图和错误副本。
func TestStreetTrialIsolation(t *testing.T) {
	memo := candidates.NewMemo[denseStreetTrial](4)
	key := [32]byte{1}
	ctx := context.Background()
	calls := 0
	check := func(code string, abort bool) (*denseStreet, error) {
		inner, cancel := context.WithCancel(ctx)
		defer cancel()
		return resolveDenseStreetTrial(inner, memo, key, func() (*denseStreet, error) {
			calls++
			if abort {
				cancel()
			}
			if code != "" {
				return nil, &blueprint.Error{Code: code, Message: "末次几何错误"}
			}
			a, z := &placed{}, &placed{}
			a.output = z
			return &denseStreet{all: []*placed{a, z}, ports: []denseStreetPort{{head: a, inner: z}}}, nil
		})
	}
	const seam = "GEN_E_DENSITY_STREET_SEAM"
	if _, err := check(seam, true); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消被转成永久接缝失败 %v", err)
	}
	if _, err := check("GEN_E_TIMEOUT", false); err == nil {
		t.Fatal("超时未传播")
	}
	_, first := check(seam, false)
	var fault *blueprint.Error
	if !errors.As(first, &fault) || fault.Code != seam {
		t.Fatalf("未报告接缝试探 %v", first)
	}
	fault.Message = "修改副本"
	_, again := check("", false)
	if !errors.As(again, &fault) || fault.Code != seam || fault.Message != "末次几何错误" || calls != 3 {
		t.Fatalf("复用值被外部改写 %v 次数 %d", again, calls)
	}
	key[0]++
	a, err := check("", false)
	if err != nil {
		t.Fatal(err)
	}
	a.ports[0].head.output = nil
	z, err := check("", false)
	if err != nil || calls != 4 || z == a || z.all[0] == a.all[0] || z.all[0].output != z.all[1] || z.ports[0].head != z.all[0] || z.ports[0].inner != z.all[1] {
		t.Fatalf("独立候选的可写实体图发生共享或错链 %v", err)
	}
}
