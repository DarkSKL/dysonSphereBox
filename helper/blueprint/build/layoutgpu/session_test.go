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
