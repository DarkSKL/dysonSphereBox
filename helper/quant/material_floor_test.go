package quant

// 文件职责：核对矿量下界不会把联产、持续外供或已有产线计为必须新采。
// 使用：量化回归；边界：游戏塔位与正式交付由施工层测试。

import (
	"math"
	"testing"
)

// TestRawInputFloorUsesNetTargetsAndSupply 以铁锭和磁铁的共同原矿核对多目标需求与外供。
func TestRawInputFloorUsesNetTargetsAndSupply(t *testing.T) {
	q := Request{Targets: []Target{{ItemID: 1101, RatePerMinute: 60}, {ItemID: 1102, RatePerMinute: 30}}}
	want := func(raw int, expected float64) {
		t.Helper()
		got, err := RawInputFloor(t.Context(), q, raw)
		if err != nil || math.Abs(got-expected) > 1e-8 || got > expected {
			t.Fatalf("原料 %d 的必要量 %.12f，预期 %.12f，错误 %v", raw, got, expected, err)
		}
	}
	want(1001, 90)
	want(1002, 0)
	q.Settings.MineralizeList = map[string]bool{"磁铁": true}
	want(1001, 60)
	q.Settings.MineralizeList["铁矿"] = true
	want(1001, 0)
}

// TestRawInputFloorAllowsCoProduction 同时交付精炼油和氢时允许同一炼油厂提供两项产物。
func TestRawInputFloorAllowsCoProduction(t *testing.T) {
	q := Request{Targets: []Target{{ItemID: 1114, RatePerMinute: 60}, {ItemID: 1120, RatePerMinute: 30}}}
	base, err := Solve(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	var used float64
	for _, raw := range base.RawInputs {
		if raw.ItemID == 1007 {
			used += raw.RatePerMinute
		}
	}
	got, err := RawInputFloor(t.Context(), q, 1007)
	if err != nil || !(got > 0 && got <= used && got >= 60-1e-8) {
		t.Fatalf("联产所需原油下界 %g，普通可行账 %g，错误 %v", got, used, err)
	}
}
