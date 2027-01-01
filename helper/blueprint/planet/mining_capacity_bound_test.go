package planet

// 文件职责：核对失败区间重放和真实塔距搜索。
// 使用：确定失败的范围回归；边界：保留早停和不同岸边回退顺序。

import (
	"math"
	"testing"

	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
)

// TestMiningFailureRangeMatchesShoreRetry 比较变更请求量后的真实采矿结果和失败证据，并校验跨矿种回退不会出证据。
func TestMiningFailureRangeMatchesShoreRetry(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	probe := func(demand float64) error {
		input := miningPartialInput(demand)
		input.Plan.Mines = append(input.Plan.Mines, industryplan.Mine{ItemID: 1002, FacilityID: 2301, RatePerMinute: 50})
		req := Request{PlanetID: input.Plan.PlanetID, wet: func(Position) (bool, bool) { return false, true }, groundPad: func(p Position) bool {
			w, err := world(p)
			return err == nil && math.Hypot(float64(w.X), float64(w.Y)) < 18
		}}
		_, _, err := placeMining(t.Context(), &req, input, catalog)
		return err
	}
	receipt := MiningFailureRangeFromError(probe(150))
	if receipt == nil || receipt.MineIndex() != 0 {
		t.Fatal("同一矿种的长带和短带均失败，缺少可重放回执")
	}
	for _, requested := range []float64{90.25, 100.5, 150, 180.25} {
		failure, real := receipt.Failure(requested), probe(requested)
		if failure == nil || real == nil || failure.Error() != real.Error() || failure.AvailableRatePerMinute != 90 {
			t.Fatalf("需求 %.3f 的回执 %v，实测 %v", requested, failure, real)
		}
	}
	if receipt.Failure(90) != nil || receipt.Failure(90+1e-7) != nil {
		t.Fatal("足以进入后续矿种的需求必须重跑")
	}
	if MiningFailureRangeFromError(probe(90)) != nil {
		t.Fatal("常规带先缺铁、短带随后缺铜，不可合成单矿失败区间")
	}
}
