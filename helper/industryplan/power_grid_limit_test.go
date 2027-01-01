package industryplan

// 职责：核对纯格网边界不会把同距或不相邻的格误判不可并建；使用：自动能源回归。
// 边界：只覆盖确定不可施工的自动源，不推断实际可放数量。

import (
	"strings"
	"testing"

	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/factory/statistics/facts"
)

// TestPowerGridStrictSpacingUpperBound 逐组使用严格间距，首末恰好等距时不能合成三元组。
func TestPowerGridStrictSpacingUpperBound(t *testing.T) {
	points := []geometry.WorldPoint{{X: 0}, {X: 5}, {X: 10}, {X: 15}, {X: 20}, {X: 25}}
	if got := powerGridRingUpperBound(points, 10); got != 3 {
		t.Fatalf("等距边界应保留为两点组：%d", got)
	}
	if got := powerGridRingUpperBound(points, 10.01); got != 2 {
		t.Fatalf("严格小于间距才可组成三点组：%d", got)
	}
	wind, ok := PowerGridCapacityUpperBound(2203)
	thermal, thermalOK := PowerGridCapacityUpperBound(2213)
	if !ok || wind != 3220 || !thermalOK || thermal <= 0 || thermal > wind {
		t.Fatalf("实际格网核对失败：风机 %d 地热 %d", wind, thermal)
	}
	t.Logf("原版风机、地热候选格网互斥上界分别 %d、%d", wind, thermal)
}

// TestAutoPowerPrunesImpossibleGrid 使用同一合法燃料配置比较上界内风电、超界自动换源以及固定电源。
func TestAutoPowerPrunesImpossibleGrid(t *testing.T) {
	req := Request{EnablePower: true, Energy: EnergySettings{Default: EnergyChoice{Mode: "auto"}, AllowedFacilityIDs: []int{2203, 2204}}}
	c := energyCandidateForTest(t, req, map[int64]float64{701: 1000})
	c.req.settledAutoPower = map[int64]int{701: 2203}
	catalog, err := facts.Load()
	if err != nil {
		t.Fatal(err)
	}
	want := c.world[701]
	within, err := c.chooseEnergy(want, 965.9, catalog)
	if err != nil || within.FacilityID != 2203 || within.Count != 3220 {
		t.Fatalf("上界以内误筛：%+v %v", within, err)
	}
	over, err := c.chooseEnergy(want, 966.1, catalog)
	if err != nil || over.FacilityID != 2204 {
		t.Fatalf("自动候选未换到获准备用电源：%+v %v", over, err)
	}
	c.req.Energy.AllowedFacilityIDs = []int{2203}
	if _, err := c.chooseEnergy(want, 966.1, catalog); err == nil || !strings.Contains(err.Error(), "3220") {
		t.Fatalf("缺少真实格网上界诊断：%v", err)
	}
	c.req.Energy.Default = EnergyChoice{Mode: "fixed", FacilityID: 2203}
	fixed, err := c.chooseEnergy(want, 966.1, catalog)
	if err != nil || fixed.FacilityID != 2203 || fixed.Count <= 3220 {
		t.Fatalf("指定电源不应被自动筛选：%+v %v", fixed, err)
	}
}
