package build

// 文件职责：验证临时规则文档与源和并行执行之间的所有权。
// 使用：对照通用深拷贝，并行修改和回收；边界：保留 nil、空切片、未解释的尾字节与负零。

import (
	"math"
	"reflect"
	"sync"
	"testing"

	"DysonSphereBox/helper/blueprint"
)

// TestRuleBuildingScratchIsolation 职责：验证互不相干的图纸复用同类暂存；使用：污染副本再核对原图和普通拷贝；边界：切片容量不得向后续物品泄露。
func TestRuleBuildingScratchIsolation(t *testing.T) {
	shared := []int32{12, 34, 56}
	source := blueprint.Document{Areas: []blueprint.Area{{TropicAnchor: 3}}, RawTail: []byte{4}, Buildings: []blueprint.Building{
		{ItemID: 2001, Yaw: float32(math.Copysign(0, -1)), Parameters: shared[:1], RawTail: []byte{2, 3}},
		{ItemID: 2002, Parameters: shared[1:], RawTail: []byte{}}, {ItemID: 2014, Parameters: []int32{}}, {ItemID: 2302},
	}}
	base := newFinalizationCloner().blueprintDocument(source)
	for _, records := range [][]blueprint.Building{nil, {}, source.Buildings, source.Buildings[2:]} {
		d := source
		d.Buildings = records
		s := borrowRuleBuildings()
		got := s.copyDocument(newFinalizationCloner(), d)
		if !reflect.DeepEqual(got, d) || !sameRuleDocument(got, d) {
			t.Fatal("工作文档与原图不一致")
		}
		if len(records) == 4 {
			got.Buildings[0].Parameters[0] = 10
			if sameRuleDocument(got, d) {
				t.Fatal("未识别参数修改")
			}
			got.Buildings[0].Parameters = append(got.Buildings[0].Parameters, 77)
			if got.Buildings[1].Parameters[0] != 34 {
				t.Fatal("追加参数覆盖了下一台机器")
			}
			got.Buildings[0].RawTail[0] = 89
			got.Buildings[0].ItemID = 1001
		}
		got.Areas[0].TropicAnchor = 7
		got.RawTail[0] = 8
		s.release()
		if !reflect.DeepEqual(base, source) || !sameRuleDocument(base, source) {
			t.Fatal("规则文档或回收写入了原图")
		}
	}
	var group sync.WaitGroup
	for i := range 12 {
		group.Add(1)
		go func() {
			defer group.Done()
			for j := range 120 {
				s := borrowRuleBuildings()
				d := s.copyDocument(newFinalizationCloner(), base)
				if !reflect.DeepEqual(d, base) {
					t.Error("复用了上一份图纸中的旧数据")
					return
				}
				d.Buildings[0].Parameters[0] = int32(i + j)
				d.Buildings[0].RawTail[1] = byte(i)
				s.release()
			}
		}()
	}
	group.Wait()
	if !sameRuleDocument(base, source) {
		t.Fatal("并行执行破坏原图")
	}
}

// BenchmarkRuleBuildingScratch 职责：比较每条规则复制建筑的时间及分配；使用：含重复参数和原始空记录的大图；边界：不计入生成或游戏总耗时。
func BenchmarkRuleBuildingScratch(b *testing.B) {
	d := blueprint.Document{Buildings: make([]blueprint.Building, 2500)}
	for i := range d.Buildings {
		d.Buildings[i].Index = int32(i)
		if i%4 == 0 {
			d.Buildings[i].Parameters = []int32{12, 4, 7}
		}
	}
	for _, reuse := range []bool{false, true} {
		name := "独立复制"
		if reuse {
			name = "独占暂存"
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				c := newFinalizationCloner()
				var doc blueprint.Document
				var scratch *ruleBuildingScratch
				if reuse {
					scratch = borrowRuleBuildings()
					doc = scratch.copyDocument(c, d)
				} else {
					doc = c.blueprintDocument(d)
				}
				if doc.Buildings[2499].Index != 2499 {
					b.Fatal("建筑未复制")
				}
				if reuse {
					scratch.release()
				}
			}
		})
	}
}
