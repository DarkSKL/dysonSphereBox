package transport

// 文件职责：核验原版传送带与分拣器精确有理数运力表及零容差拆带边界。
// 使用：由 go test ./helper/transport 运行；边界：只测试离线版本锁定数值，不依赖外部游戏安装。

import (
	"testing"

	"DysonSphereBox/utils/exact"
)

// TestBeltAndInserterExactCapacity 职责：校验带速精确整数、Mk.IV 跨两格 3600/7 及 360 vs 360+1e-12 拆带边界。
func TestBeltAndInserterExactCapacity(t *testing.T) {
	wantBelts := map[int]int64{1: 360, 2: 720, 3: 1800}
	for lv, want := range wantBelts {
		r, err := BeltCapacityRat(lv)
		if err != nil || !exact.Equal(r, exact.Int(want)) {
			t.Fatalf("BeltCapacityRat(%d) = %v, %v; want %d", lv, r, err, want)
		}
	}

	// 按当前原版 tick 公式核验 Mk.IV 跨两格恰为 3600/7 件/min。
	mk4Reach2, err := InserterCapacityRat(4, 2)
	if err != nil || !exact.Equal(mk4Reach2, exact.Frac(3600, 7)) {
		t.Fatalf("InserterCapacityRat(4, 2) = %v, %v; want 3600/7", mk4Reach2, err)
	}
	// 所有合法等级 1..4 × 跨度 1..3 均应返回正有限有理数且兼容投影一致。
	for lv := 1; lv <= 4; lv++ {
		for reach := 1; reach <= 3; reach++ {
			r, rErr := InserterCapacityRat(lv, reach)
			f, fErr := InserterCapacityPerMinute(lv, reach)
			if rErr != nil || fErr != nil || !exact.IsPositive(r) || !exact.FloatMatches(f, r) {
				t.Fatalf("inserter(%d,%d) exact=%v err=%v compat=%v err=%v", lv, reach, r, rErr, f, fErr)
			}
		}
	}

	// 360/min 恰为 1 路，360 + 1e-12 必须拆为 2 路且两路精确之和等于原值。
	oneLane, err := SplitLanesRat(exact.Int(360), 1)
	if err != nil || len(oneLane) != 1 || !exact.Equal(oneLane[0], exact.Int(360)) {
		t.Fatalf("SplitLanesRat(360, 1) = %v, %v", oneLane, err)
	}
	over, _ := exact.ParseRat("360.000000000001")
	twoLanes, err := SplitLanesRat(over, 1)
	if err != nil || len(twoLanes) != 2 || !exact.Equal(exact.Sum(twoLanes...), over) {
		t.Fatalf("SplitLanesRat(360+1e-12, 1) = %v, %v", twoLanes, err)
	}
}
