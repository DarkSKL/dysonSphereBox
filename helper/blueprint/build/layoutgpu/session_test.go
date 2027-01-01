package layoutgpu

import (
	"context"
	"errors"
	"testing"
)

type failingDevice struct{ calls, closes int }

func (*failingDevice) name() string { return "测试显卡" }
func (d *failingDevice) witnesses(_, _ []Bounds, _, _ int) ([]uint32, error) {
	d.calls++
	return []uint32{0xffffffff}, errors.New("设备已断开")
}
func (d *failingDevice) close() { d.closes++ }

func TestDispatchFailureDiscardsPartialBatchAndResumesOnCPU(t *testing.T) {
	ctx, session := WithSession(t.Context())
	card := &failingDevice{}
	session.device = card
	box := []Bounds{{}}
	if FromContext(ctx) != session || FromContext(t.Context()) != nil {
		t.Fatal("GPU 状态应只属于勾选的订单")
	}
	for range 2 {
		if result := session.Witnesses(ctx, box, box, 1, 1); result != nil {
			t.Fatal("设备失败后的部分结果不能剔除候选")
		}
	}
	r := session.Report()
	if FromContext(ctx) != nil || r.Fallback == "" || r.Device != "" || r.Batches != 0 || r.Rejected != 0 {
		t.Fatalf("CPU 回退状态错误：%+v", r)
	}
	session.Close()
	if card.calls != 1 || card.closes != 1 {
		t.Fatalf("重复派发或释放设备：%+v", card)
	}
}

func TestCancelledBatchDoesNotOpenDevice(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	ctx, s := WithSession(ctx)
	cancel()
	if cells := s.Witnesses(ctx, nil, nil, 0, 0); cells != nil || s.device != nil || s.Report() != (Report{}) {
		t.Fatal("已取消的批次不应创建设备或改写设备状态")
	}
	s.Close()
}

func TestDeviceReturnsCollisionWitnessAtTranslatedCell(t *testing.T) {
	ctx, s := WithSession(t.Context())
	defer s.Close()
	a := []Bounds{{Low: [4]float32{-.3, 0, -.3, 0}, High: [4]float32{.3, 1, .3, 0}}}
	b := []Bounds{{Low: [4]float32{2.7, 0, 1.7, 0}, High: [4]float32{3.3, 1, 2.3, 0}}}
	cells := s.Witnesses(ctx, a, b, 8, 4)
	if cells == nil {
		t.Skip("此机没有可用的 GPU 计算队列：", s.Report().Fallback)
	}
	for i, pair := range cells {
		if (i == 2*8+3 && pair != 0xffffffff) || (i != 2*8+3 && pair != 0) {
			t.Fatalf("平移格点 %d 证据错误：%x", i, pair)
		}
	}
	if r := s.Report(); r.Device == "" || r.Batches != 1 || r.Rejected != 0 {
		t.Fatalf("设备执行记录错误：%+v", r)
	}
	if same := s.Witnesses(ctx, a, b, 8, 4); same[19] != 0xffffffff || s.Report().CacheHits != 1 || s.Report().Batches != 1 {
		t.Fatal("相同轮廓应复用本单的设备结果")
	}
	b[0].Low[0] += 2
	b[0].High[0] += 2
	if changed := s.Witnesses(ctx, a, b, 8, 4); changed[19] != 0 || changed[21] != 0xffffffff || s.Report().Batches != 2 {
		t.Fatal("轮廓移动后须按新位置重新计算")
	}
	t.Logf("实际设备 %s", s.Report().Device)
}

// TestDeviceResidentBoundsFollowEveryBatch 核对变更格网、移动数量、固定几何时仍按当前批次读回。
func TestDeviceResidentBoundsFollowEveryBatch(t *testing.T) {
	d, err := openDevice()
	if err != nil {
		t.Skip("此机没有可用的 GPU 计算队列：", err)
	}
	defer d.close()
	box := func(x, z float32) Bounds {
		return Bounds{Low: [4]float32{x - .3, 0, z - .3}, High: [4]float32{x + .3, 1, z + .3}}
	}
	for _, tc := range []struct {
		moving, fixed []Bounds
		width, cell   int
		witness       uint32
	}{
		{[]Bounds{box(0, 0)}, []Bounds{box(3, 2)}, 8, 19, 0xffffffff},
		{[]Bounds{box(1, 0)}, []Bounds{box(3, 2)}, 8, 18, 0xffffffff},
		{[]Bounds{box(1, 0)}, []Bounds{box(3, 2)}, 9, 20, 0xffffffff},
		{[]Bounds{box(10, 10), box(1, 0)}, []Bounds{box(3, 2)}, 9, 20, 0xfffffffe},
		{[]Bounds{box(10, 10), box(1, 0)}, []Bounds{box(4, 2)}, 9, 21, 0xfffffffe},
		{[]Bounds{box(0, 0)}, []Bounds{box(3, 2)}, 8, 19, 0xffffffff},
	} {
		cells, err := d.witnesses(tc.moving, tc.fixed, tc.width, 4)
		if err != nil {
			t.Fatal(err)
		}
		for i, pair := range cells {
			if i == tc.cell && pair != tc.witness || i != tc.cell && pair != 0 {
				t.Fatalf("批次宽=%d、预期证据格=%d，实际格 %d=%x", tc.width, tc.cell, i, pair)
			}
		}
	}
}

// TestDeviceWitnessAtLastGridCell 核对 uint32 证据的最后一个设备格；超限时保持完整 CPU 路径。
func TestDeviceWitnessAtLastGridCell(t *testing.T) {
	ctx, s := WithSession(t.Context())
	defer s.Close()
	moving := []Bounds{{Low: [4]float32{-.3, 0, -.3}, High: [4]float32{.3, 1, .3}}}
	fixed := []Bounds{{Low: [4]float32{254.7, 0, 254.7}, High: [4]float32{255.3, 1, 255.3}}}
	if s.Witnesses(ctx, moving, fixed, 257, 256) != nil || s.Report().Batches != 0 {
		t.Fatal("超过设备格数上限的轮廓应不提交批次，由 CPU 完整处理")
	}
	cells := s.Witnesses(ctx, moving, fixed, 256, 256)
	if cells == nil {
		t.Skip("此机没有可用的 GPU 计算队列：", s.Report().Fallback)
	}
	if len(cells) != MaxCells || cells[MaxCells-1] != ^uint32(0) || cells[MaxCells-2] != 0 {
		t.Fatal("最后一个证据格被遗漏，或前一格被覆盖")
	}
}
