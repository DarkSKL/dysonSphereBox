package industryplan

// 职责：核对制造额定前块的净流、额定能力和浮点尾量；使用：充分开发分块回归；边界：不生成整星蓝图。

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestRatedFactoryBlockConservation 对拍普通、喷涂联产、带循环产物与满载边界。
func TestRatedFactoryBlockConservation(t *testing.T) {
	data, err := quant.LoadVanillaDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewPCG(2927, 16384))
	for _, recipe := range []struct{ item, id, mode, points int }{
		{1101, 1, 0, 0}, {1114, 16, 2, 4}, {1109, 58, 1, 4}, {1305, 52, 0, 0},
	} {
		t.Run(fmt.Sprint(recipe.id), func(t *testing.T) {
			seed := moduleTestPlan(t, recipe.item, recipe.id, 100, recipe.mode, recipe.points)
			one := seed.Productions[0].Capacity.OutputPerMachinePerMinute
			rates := []float64{32 * one, 64 * one, math.Nextafter(64*one, 0), 64*one + .0000001}
			for i := 0; i < 12; i++ {
				rates = append(rates, one*(33+rng.Float64()*196))
			}
			rated := 0
			for _, rate := range rates {
				original := moduleTestPlan(t, recipe.item, recipe.id, rate, recipe.mode, recipe.points)
				before, _ := json.Marshal(original)
				result, err := splitFactoryProductions(t.Context(), original, true)
				if err != nil {
					t.Fatal(err)
				}
				assertRatedFactoryTotals(t, data, original, result)
				after, _ := json.Marshal(original)
				if string(before) != string(after) {
					t.Fatal("分块改写了原量化")
				}
				for i, block := range result.Productions[:len(result.Productions)-1] {
					if math.Abs(block.Capacity.Utilization-1) < 1e-12 {
						rated++
						if !reflect.DeepEqual(block, result.Productions[0]) {
							t.Fatalf("完整额定块的模板输入不同：块 %d", i)
						}
					}
				}
			}
			if rated < 12 {
				t.Fatalf("随机对拍中没有实际使用额定前块，命中 %d", rated)
			}
		})
	}
}

// assertRatedFactoryTotals 同时核对净/毛流向量、安装容量和有限原料需求不变。
func assertRatedFactoryTotals(t *testing.T, data *quant.Dataset, original, result quant.Result) {
	t.Helper()
	a, b := original, result
	a.Productions, b.Productions = nil, nil
	a.FlowGraph, b.FlowGraph = nil, nil
	a.Statistics, b.Statistics = nil, nil
	if !reflect.DeepEqual(a, b) {
		t.Fatal("全局采购、目标或其他量化字段改变")
	}
	cursor := 0
	for _, source := range original.Productions {
		count := 1 + (source.MachineCount-1)/32
		blocks := result.Productions[cursor : cursor+count]
		cursor += count
		rowTotals := func(row quant.Production) []float64 {
			return []float64{float64(row.MachineCount), row.ExactMachineCount, row.RoundingMargin, row.OutputCount, row.PowerMW,
				row.Capacity.OutputPerMinute, row.Capacity.PowerMW}
		}
		rowRates := func(row quant.Production) [][]quant.ItemRate {
			return [][]quant.ItemRate{row.Inputs, row.Outputs, row.Capacity.Inputs, row.Capacity.Outputs, row.Capacity.GrossInputs, row.Capacity.GrossOutputs}
		}
		totals := make([]float64, len(rowTotals(source)))
		flows := make([]map[int]float64, 6)
		for i := range flows {
			flows[i] = make(map[int]float64)
		}
		for _, row := range blocks {
			if _, err := quant.ValidatedProductionCapacity(data, row); err != nil {
				t.Fatal(err)
			}
			if row.Capacity.Utilization < 0 || row.Capacity.Utilization > 1+1e-12 || row.PowerMW < 0 {
				t.Fatalf("利用率或功耗非法：%+v", row)
			}
			for i, value := range rowTotals(row) {
				totals[i] += value
			}
			for i, group := range rowRates(row) {
				for _, value := range group {
					flows[i][value.ItemID] += value.RatePerMinute
				}
			}
		}
		for i, expected := range rowTotals(source) {
			if math.Abs(totals[i]-expected) > quant.FlowTolerance(totals[i], expected) {
				t.Fatalf("标量 %d 不守恒：%g != %g", i, totals[i], expected)
			}
		}
		for i, group := range rowRates(source) {
			for _, expected := range group {
				actual := flows[i][expected.ItemID]
				if math.Abs(actual-expected.RatePerMinute) > quant.FlowTolerance(actual, expected.RatePerMinute) {
					t.Fatalf("流型 %d 物品 %d 不守恒：%g != %g", i, expected.ItemID, actual, expected.RatePerMinute)
				}
				delete(flows[i], expected.ItemID)
			}
			if len(flows[i]) > 0 {
				t.Fatal("出现原始产线不存在的物料")
			}
		}
	}
	if cursor != len(result.Productions) || result.FlowGraph == nil {
		t.Fatal("切分后的生产行或物料图不完整")
	}
}
