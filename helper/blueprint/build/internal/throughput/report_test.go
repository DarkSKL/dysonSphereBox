package throughput

// 文件职责：锁住成图说明和自动换档的不同准入边界。使用：以最小网络检查仓罐守恒及监测器。
// 边界：库存不视为流量来源，已完成的外口验证和原型几何仍由工作流负责。

import (
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
)

// TestStorageOnlyInReport 职责：普通箱、打开的液罐和独立监测器可只读验算。使用：逐个断开实际路径。边界：禁用无原型、破坏收支或向监测器借料。
func TestStorageOnlyInReport(t *testing.T) {
	data, err := quant.LoadVanillaDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int16{2101, 2106, 2030} {
		b, p, l, x := sampleLine(52.5, 1)
		if id == 2030 {
			b = append(b, blueprint.Building{Index: int32(len(b)), ItemID: id, InputObjIdx: -1, OutputObjIdx: -1})
		} else {
			b[1].ItemID = id
			if id == 2106 {
				b[1].Parameters = []int32{1, 1}
			}
		}
		check := func(want bool) {
			t.Helper()
			if ReportCapacity(t.Context(), b, p, l, x, 95, data).Feasible != want {
				t.Fatalf("设备 %d 的只读运力结果应为 %t", id, want)
			}
			if _, ok := Evaluate(t.Context(), b, p, l, x, 95); ok || Fits(t.Context(), b, p, l, x, 95, nil) {
				t.Fatalf("成图专用设备 %d 被引入调整路径", id)
			}
		}
		check(true)
		if ReportCapacity(t.Context(), b, p, l, x, 95, nil).Feasible {
			t.Fatal("不应接受缺失的原型")
		}
		switch id {
		case 2101:
			b[4].OutputObjIdx = -1
		case 2106:
			b[1].Parameters[0] = 0
		case 2030:
			b[len(b)-1].InputObjIdx = 0
		}
		check(false)
	}
}

// TestRecycleDirections 职责：同料回流的毛输入输出不可在机器内抵消。使用：检查方向和重复添加。边界：不处理未知配方。
func TestRecycleDirections(t *testing.T) {
	data, err := quant.LoadVanillaDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	for _, recipe := range []int16{58, 121, 1} {
		for _, report := range []bool{false, true} {
			c := circuit{records: []blueprint.Building{{RecipeID: recipe}}, sites: make([]site, 1), flow: newNetwork(1)}
			if report {
				c.reporting = &loadReview{dataset: data}
			}
			a := c.addSlot(0, 1120, false)
			b := c.addSlot(0, 1120, true)
			if a < 0 || a == b || (b >= 0) != (report && recipe != 1) || c.addSlot(0, 1120, false) >= 0 || c.addSlot(0, 1120, true) >= 0 {
				t.Fatalf("配方 %d 成图检查 %t 槽位 %d/%d", recipe, report, a, b)
			}
		}
	}
}
