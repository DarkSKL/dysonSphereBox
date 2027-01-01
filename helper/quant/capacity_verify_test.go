package quant

// 文件职责：检查批量复核中的配方复用与每行负荷验算。使用：原版制造能力回归；边界：输入数据变化须由当前图重新验证。

import (
	"reflect"
	"slices"
	"testing"
)

// TestCachedRecipeStillVerifiesProduction 比较两档实际需求和原型对照，并检查复用后篡改额定与净流仍会失败。
func TestCachedRecipeStillVerifiesProduction(t *testing.T) {
	data, err := LoadVanillaDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	other := *data
	for _, rate := range []float64{600, 3185} {
		plan, err := Solve(t.Context(), Request{Targets: []Target{{ItemID: 1101, RatePerMinute: rate}}})
		if err != nil || len(plan.Productions) == 0 {
			t.Fatalf("生成铁块合同失败：%v", err)
		}
		row := plan.Productions[0]
		want, err := ValidatedProductionCapacity(&other, row)
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			got, err := ValidatedProductionCapacity(data, row)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("产量 %g 的额定流复核结果不同：%v", rate, err)
			}
			got.GrossInputs[0].RatePerMinute *= 2
		}
		changed := row
		changed.Inputs = slices.Clone(row.Inputs)
		changed.Inputs[0].RatePerMinute *= 2
		if _, err := ValidatedProductionCapacity(data, changed); err == nil {
			t.Fatal("修改铁矿需求后仍通过复核")
		}
		changed = row
		forged := *row.Capacity
		forged.PowerMW *= 2
		changed.Capacity = &forged
		if _, err := ValidatedProductionCapacity(data, changed); err == nil {
			t.Fatal("修改额定功耗后仍通过复核")
		}
	}
}
