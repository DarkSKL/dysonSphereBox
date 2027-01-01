package industryplan

// 文件职责：验证矿源缺口报告对已查、尚待调查和无矿源情形的区分，保护玩家收到的缺额与库存单位。

import (
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestConfirmedAndUnsurveyedResourceGaps 在有矿、确无矿和未查星球分别核对件数及每分钟上限。声明由玩家供给的原料沿用自己的合同。
func TestConfirmedAndUnsurveyedResourceGaps(t *testing.T) {
	stock := 73000.0
	req := Request{Mining: MiningSettings{FacilityID: 2316, SpeedMultiplier: 1, FacilityMultiplier: 1, CoveredVeins: 4}}
	base := quant.Result{Dataset: "Vanilla", RawInputs: []quant.ItemRate{{ItemID: 1001, RatePerMinute: 1000}, {ItemID: 1002, RatePerMinute: 300}, {ItemID: 1208, RatePerMinute: 10}}, ExternalInputItemIDs: []int{1208}}
	p := map[int64]Planet{101: {ID: 101, Buildable: true, ResourcesKnown: true, Resources: []Resource{{ItemID: 1001, Kind: "solid", Source: "saved", Count: 2, RemainingItems: &stock}}}}
	rows := miningSupplyGaps(req, base, p, []int64{101})
	if len(rows) != 2 || rows[0].ShortfallPerMinute != 880 || rows[0].KnownRemainingItems == nil || *rows[0].KnownRemainingItems != stock || rows[1].ShortfallPerMinute != 300 || rows[1].PendingPlanets != 0 || rows[1].UnknownPlanets != 0 {
		t.Fatalf("有矿与全档零来源的实数不符 %+v", rows)
	}
	p[102] = Planet{ID: 102, Buildable: true}
	rows = miningSupplyGaps(req, base, p, []int64{101, 102})
	if len(rows) != 2 || rows[0].PendingPlanets != 1 || rows[1].PendingPlanets != 1 {
		t.Fatalf("未查星球应保留调查标记 %+v", rows)
	}
	p[102] = Planet{ID: 102, Buildable: true, resourcesChecked: true, Resources: []Resource{{ItemID: 1000, Kind: "liquid", Source: "generated"}}}
	rows = miningSupplyGaps(req, base, p, []int64{101, 102})
	if len(rows) != 2 || rows[0].UnknownPlanets != 1 || rows[1].UnknownPlanets != 1 || rows[0].PendingPlanets != 0 {
		t.Fatalf("已知液面但矿脉精算不足，不可宣称全档缺矿 %+v", rows)
	}
}

func TestOilGapUsesWholeSaveUpperBoundAndPreservesExternal(t *testing.T) {
	const crude = 1007
	req := Request{ConstructionBeltLevel: 1, Mining: MiningSettings{SpeedMultiplier: 2}}
	plan := quant.Result{Dataset: "Vanilla", RawInputs: []quant.ItemRate{{ItemID: crude, RatePerMinute: 1000}}}
	planet := func(id int64, rate float64) Planet {
		return Planet{ID: id, Buildable: true, ResourcesKnown: true, Resources: []Resource{{
			ItemID: crude, Kind: "oil", Source: "saved", Count: 1, BaseRatePerMinute: rate, OilWellRatesPerMinute: []float64{rate},
		}}}
	}
	planets := map[int64]Planet{1: planet(1, 500), 2: planet(2, 600), 3: planet(3, 700)}
	if got := miningSupplyGaps(req, plan, planets, []int64{1, 2, 3}); len(got) != 0 {
		t.Fatalf("单星所有井受限不能被当作全档缺口：%+v", got)
	}
	planets[3] = planet(3, 0) // 完整的逐井记录证实这口井已无产出。
	got := miningSupplyGaps(req, plan, planets, []int64{1, 2, 3})
	if len(got) != 1 || got[0].AvailablePerMinute != 720 || got[0].ShortfallPerMinute != 280 || got[0].UnknownPlanets != 0 {
		t.Fatalf("已知地质出带上限应标成缺口下限：%+v", got)
	}
	plan.ExternalInputItemIDs = []int{crude}
	if got := miningSupplyGaps(req, plan, planets, []int64{1, 2, 3}); len(got) != 0 {
		t.Fatalf("明确由玩家供应的原油不能再发布矿源缺口：%+v", got)
	}
}
