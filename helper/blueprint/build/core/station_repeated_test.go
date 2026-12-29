package build

// 文件职责：核对普通整塔分区的适用边界、整数守恒与净距预留。
// 使用：直接构造单工序毛流。边界：完整球面投影和运输能力仍按生成的原串另验。

import (
	"context"
	"math"
	"testing"

	"DysonSphereBox/utils/exact"
)

// TestRepeatedStationScope 职责：限制候选适用范围。使用：在大厂阈值两侧及两种坡度设置下检查。边界：保留叠层、曲速与密铺的原分支。
func TestRepeatedStationScope(t *testing.T) {
	for _, machines := range []int{255, 256, 1024, 1905, 1906, 2047, 2048, 2049} {
		input := directCapacityInput(machines)
		req := &input.request
		req.Mode, req.Density = 3, densityStandard
		req.Setting.MaxMachineInALine = 15
		req.Setting.WorkbenchMaxCount = 15
		input.graph.Edges[0].ID, input.graph.Edges[1].ID = "in", "out"
		input.graph.Edges[0].TargetNodeID, input.graph.Edges[1].SourceNodeID = "process", "process"
		f := req.productions[0].facts
		f.ConfiguredGrossInputs = map[int]materialRate{10: exact.Int(int64(machines * 60))}
		f.ConfiguredGrossOutputs = map[int]materialRate{20: exact.Int(int64(machines * 60))}
		rows := (machines + 14) / 15
		check := func(want bool) {
			t.Helper()
			towers, ok := repeatedStationCount(input, input.dataset.Recipes[0], rows)
			if ok != want || ok && towers != (machines-1)/56+1 {
				t.Fatalf("%d 台得到 %d 塔，资格 %t，应为 %t", machines, towers, ok, want)
			}
		}
		check(machines >= 1906)
		normal := rows
		rows = 128
		check(machines >= 256)
		rows = normal
		req.Mode, req.Setting.DisableVerticalBelts = 4, true
		check(machines >= 1906)
		req.Setting.StationInputPilerLevel = 2
		check(false)
		req.Setting.StationInputPilerLevel, req.Setting.RequestStationWarpers = 1, true
		check(false)
		req.Setting.RequestStationWarpers, req.Density = false, densityDense
		check(false)
		req.Density, req.Mode = densityStandard, 2
		check(false)
		req.Mode, input.graph.Edges[1].SourceNodeID = 3, "other"
		check(false)
	}
}

// TestRepeatedStationCapacity 职责：比较整行与进出料极限。使用：共带和独占进料临界各取相邻有理数。边界：单排无余量时不能冒用多塔。
func TestRepeatedStationCapacity(t *testing.T) {
	for _, v := range []struct {
		in, out     materialRate
		limit, want int
	}{
		{exact.Int(34200), exact.Int(17100), 15, 5},
		{exact.Frac(34200000001, 1000000), exact.Int(17100), 15, 6},
		{exact.Int(34200), exact.Frac(17100000001, 1000000), 15, 6},
		{exact.Int(34200), exact.Int(17100), 8, 7},
		{exact.Int(34200), exact.Int(17100), 1, 0},
		{exact.Int(34200), exact.Int(0), 15, 0},
	} {
		got, ok := stationCountForGross(200, v.limit, v.in, v.out, exact.Int(1800))
		if got != v.want || ok != (v.want > 0) {
			t.Fatalf("毛流 %v/%v 行上限 %d 得 %d 塔，预期 %d", v.in, v.out, v.limit, got, v.want)
		}
	}
	for _, n := range []int{256, 257, 1023, 2047, 2048, 2049, 3072, 4096} {
		total := 0
		towers := (n-1)/56 + 1
		for j := 0; j < towers; j++ {
			for _, m := range stationBlockRows(n, towers, j) {
				if m < 1 || m > 14 {
					t.Fatalf("行长越界 %d 台，第 %d 塔 %d 台", n, j, m)
				}
				total += m
			}
		}
		if total != n {
			t.Fatalf("原定 %d 台只分配了 %d 台", n, total)
		}
	}
}

// TestRepeatedStationGrid 职责：检查狭长厂房可在单带装下时优先用足纬向。使用：覆盖两种塔及低带速的短行。边界：仅核对装箱预留。
func TestRepeatedStationGrid(t *testing.T) {
	for _, item := range []int16{2103, 2104} {
		for _, span := range []float64{24, 94} {
			cols, width, step, offset := stationBlockGrid(context.Background(), 37, span, 10, item, DefaultLayoutShapePolicy())
			minimum := math.Sqrt(float64(surfaceStationDistanceLimit(item, item))) / planarGridLength
			if span == 94 && cols != 3 || width < span || 2*step < minimum || width < minimum || math.Hypot(min(offset, width-offset), step) < minimum {
				t.Fatalf("塔 %d 原宽 %v，预留 %d 列、间距 %v×%v、错位 %v", item, span, cols, width, step, offset)
			}
		}
	}
}
