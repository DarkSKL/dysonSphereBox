package throughput

// 文件职责：验证全速上界、整种物料统一降档以及错误输入的保守回退。
// 使用：以小型可手算的机组逐项改变条件。边界：不使用分析器浮点结果作内部求解的判据。

import (
	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
	"context"
	"reflect"
	"slices"
	"testing"
)

// materialFixture 职责：模拟输入每分钟 60、输出每分钟 30 的一台机器。使用：以一级进料臂建立 2/3 的必需利用率。边界：两端均无共用臂。
func materialFixture() ([]blueprint.Building, quant.Result, []Line, []Port) {
	b, p, l, x := sampleLine(60, 1)
	b[0].ItemID = 2003
	b[1].ItemID = 2002
	b[4].ItemID = 2013
	p.Productions[0].Capacity = &quant.ProductionCapacity{Basis: "configured-full-load", GrossInputs: []quant.ItemRate{{ItemID: 1001, RatePerMinute: 90}}, GrossOutputs: []quant.ItemRate{{ItemID: 1101, RatePerMinute: 45}}}
	return b, p, l, x
}

// TestMaterialUpperBounds 职责：只有明确小于目标设备能力才可降档。使用：检查边界两侧和倍数约束。边界：满负荷量不得偷换成计划量。
func TestMaterialUpperBounds(t *testing.T) {
	for _, tc := range []struct {
		full      float64
		belt, arm int16
	}{
		{45, 2001, 2011}, {59.999999, 2001, 2011}, {60, 2001, 2012}, {60.000001, 2001, 2012},
		{120, 2001, 2013}, {239.999999, 2001, 2013}, {240, 2002, 2013},
	} {
		b, p, l, x := materialFixture()
		p.Productions[0].Capacity.GrossOutputs[0].RatePerMinute = tc.full
		original := slices.Clone(b)
		edits := Conserve(t.Context(), b, p, l, x, 95, nil)
		if !reflect.DeepEqual(b, original) {
			t.Fatal("省料试算写入原图")
		}
		for _, e := range edits {
			if b[e.Index].ItemID != e.From || e.To >= e.From {
				t.Fatalf("非法降档 %+v", e)
			}
			b[e.Index].ItemID = e.To
		}
		if b[0].ItemID != 2001 || b[1].ItemID != tc.belt || b[3].ItemID != 2011 || b[4].ItemID != tc.arm || !Fits(t.Context(), b, p, l, x, 95, nil) {
			t.Fatalf("满速 %g 的试算不符 %+v", tc.full, edits)
		}
	}
}

// TestMaterialRefusals 职责：检查不可信满载数据、虚假升档及超时均无变更。使用：单独构造异常。边界：不能带着部分建议继续。
func TestMaterialRefusals(t *testing.T) {
	for k := range 13 {
		b, p, l, x := materialFixture()
		ctx := t.Context()
		var prior []Change
		switch k {
		case 0:
			p.Productions[0].Capacity = nil
		case 1:
			p.Productions[0].Capacity.Basis = "expected"
		case 2:
			p.Productions[0].Capacity.GrossOutputs[0].RatePerMinute = 29
		case 3:
			p.Productions[0].Capacity.GrossInputs[0].ItemID = 2103
		case 4:
			prior = []Change{{1, 9999, 2002, 2003}}
		case 5:
			prior = []Change{{2, 1101, 2302, 2303}}
		case 6:
			prior = []Change{{4, 1101, 2013, 2014}}
		case 7:
			prior = []Change{{1, 1101, 2002, 2003}, {1, 1101, 2002, 2003}}
		case 8:
			b[3].InputObjIdx = -1
			prior = []Change{{3, 1001, 2011, 2012}}
		case 9:
			b[0].OutputObjIdx = 0
		case 10:
			p.Productions[0].IncreasePoints = 4
		case 11:
			x[0].Rate = nil
		case 12:
			var cancel context.CancelFunc
			ctx, cancel = context.WithCancel(ctx)
			cancel()
		}
		if changes := Conserve(ctx, b, p, l, x, 95, prior); len(changes) != 0 {
			t.Fatalf("异常 %d 仍返回建议 %+v", k, changes)
		}
	}
}

// TestMaterialLevels 职责：核对已升档处、四级分拣器和同物料的其他档位。使用：改变原型不改目标。边界：不把升档重新撤销成原有瓶颈。
func TestMaterialLevels(t *testing.T) {
	b, p, l, x := materialFixture()
	b[4].ItemID = 2014
	changes := Conserve(t.Context(), b, p, l, x, 95, []Change{{1, 1101, 2002, 2003}})
	if !reflect.DeepEqual(changes, []Change{{0, 1001, 2003, 2001}}) {
		t.Fatalf("错误更换已固定设备 %+v", changes)
	}
	b = append(b, blueprint.Building{Index: 5, ItemID: 2002, InputObjIdx: -1, OutputObjIdx: 0})
	b[0].InputObjIdx = 5
	x[0].Index = 5
	changes = Conserve(t.Context(), b, p, l, x, 95, nil)
	if !reflect.DeepEqual(changes, []Change{{1, 1101, 2002, 2001}}) {
		t.Fatalf("错误更换混档物料 %+v", changes)
	}
}

// TestConserveSharedArms 职责：核对争用同一种物料的不同工序不改变各取料臂的速度。
// 使用：给相同总需求建立两条独立工序，同时检查其供应带和输出带。边界：即使每台自身有余量也不改变竞争臂。
func TestConserveSharedArms(t *testing.T) {
	b, p, l, x := sampleLine(60, 2)
	b[0].ItemID, b[1].ItemID = 2003, 2003
	b[4].ItemID, b[7].ItemID = 2013, 2013
	for _, i := range []int{3, 6} {
		b[i].ItemID = 2012
	}
	p.Productions = append(p.Productions, p.Productions[0])
	for k := range p.Productions {
		r := &p.Productions[k]
		r.MachineCount = 1
		r.ExactMachineCount = .75
		r.Inputs = []quant.ItemRate{{ItemID: 1001, RatePerMinute: 30}}
		r.Outputs = []quant.ItemRate{{ItemID: 1101, RatePerMinute: 15}}
		r.Capacity = &quant.ProductionCapacity{Basis: "configured-full-load", GrossInputs: []quant.ItemRate{{ItemID: 1001, RatePerMinute: 40}}, GrossOutputs: []quant.ItemRate{{ItemID: 1101, RatePerMinute: 20}}}
	}
	l = []Line{{0, []int{2}}, {1, []int{5}}}
	changes := Conserve(t.Context(), b, p, l, x, 95, nil)
	if len(changes) != 0 {
		t.Fatalf("共享物料降档不符合割集约束 %+v", changes)
	}
}
