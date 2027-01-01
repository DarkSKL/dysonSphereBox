package industryplan

import (
	"maps"
	"math"
	"strings"
	"testing"

	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/helper/quant"
)

// TestRepairEnergyAttemptsRequiresFullSameInput 核对只消除来源与用途都相同的失败候选；资源新增、真实差额与临时错误仍重算。
func TestRepairEnergyAttemptsRequiresFullSameInput(t *testing.T) {
	attempts := repairEnergyAttempts{}
	planets := map[int64]Planet{1802: {ResourcesKnown: true}, 303: {}}
	oil := resourceSite{planetID: 1802, itemID: 1007}
	base := assignment{sourceLimits: map[resourceSite]float64{oil: 6480},
		surveyedMining: map[int]map[int64]float64{1007: {303: 7597.853917}}}
	invocations := 0
	evaluate := func() Result {
		invocations++
		return Result{Status: "infeasible", External: []External{{Kind: "resource-shortfall"}}}
	}
	_, first := attempts.run(t.Context(), planets, base, evaluate)
	preferred := base
	preferred.surveyedMining = map[int]map[int64]float64{1007: {303: 7597.853917}}
	_, repeated := attempts.run(t.Context(), planets, preferred, evaluate)
	if !first || repeated || invocations != 1 {
		t.Fatalf("同值不同指针的实勘优先候选应只算一次：%v、%v、%d", first, repeated, invocations)
	}
	preferred.sourceLimits = maps.Clone(preferred.sourceLimits)
	preferred.sourceLimits[oil] = math.Nextafter(preferred.sourceLimits[oil], math.Inf(1))
	_, different := attempts.run(t.Context(), planets, preferred, evaluate)
	if !different || invocations != 2 {
		t.Fatalf("只差一个浮点单位的出油量也必须重新计算：%v、%d", different, invocations)
	}
	planets[303] = Planet{resourcesChecked: true}
	_, rechecked := attempts.run(t.Context(), planets, base, evaluate)
	if !rechecked || invocations != 3 {
		t.Fatalf("新勘察后不能重放此前失败：%v、%d", rechecked, invocations)
	}
	base.powerMultipliers = map[int64]float64{1802: 1.01}
	flaky := func() Result { return Result{Status: "infeasible", Warnings: []string{"Q_E_TIMEOUT: 量化超时"}} }
	_, timed := attempts.run(t.Context(), planets, base, flaky)
	_, retried := attempts.run(t.Context(), planets, base, evaluate)
	if !timed || !retried || invocations != 4 {
		t.Fatalf("临时量化超时不能成为已确定失败：%v、%v、%d", timed, retried, invocations)
	}
}

// TestExpansionPowerRetryStillRequiresFuel 用204号星历史风机溢出量级复现原燃料能供与新矿限耗尽的两条路径。
func TestExpansionPowerRetryStillRequiresFuel(t *testing.T) {
	const id, fuel, furnace = int64(204), 1803, 2210
	req := Request{Preference: "construction", EnablePower: true, EnableFuel: true,
		Energy: EnergySettings{Default: EnergyChoice{Mode: "auto"}, AllowedFacilityIDs: []int{2203, furnace}},
		Dyson:  DysonSettings{Mode: "external"}}
	previous := Result{Verified: true, AchievedTargets: []quant.Target{{ItemID: 6006, RatePerMinute: 6000}},
		EnergyNeeds: []quant.ItemRate{{ItemID: fuel, RatePerMinute: 30}},
		Actuals: map[int64]PlanetActual{id: {Power: &PowerPlan{FacilityID: furnace, RequiredMW: 185.7716480125, Sources: []PowerSource{
			{FacilityID: furnace, FuelItemID: fuel, Count: 3, PowerMW: 216},
		}}}}}
	base := quant.Result{Targets: []quant.Target{{ItemID: 6006, RatePerMinute: 6600}}}
	warm, ok := expansionPowerRetry(req, assignment{}, previous, base)
	if !ok || warm.preferredAutoPower[id] != furnace || math.Abs(warm.initialFuel[0].RatePerMinute-33) > 1e-8 || previous.EnergyNeeds[0].RatePerMinute != 30 {
		t.Fatalf("必须用上一档实装炉和独立燃料初值暖启：%+v", warm)
	}
	load := 1249.8
	c := energyCandidateForTest(t, req, map[int64]float64{id: load})
	c.ctx = t.Context()
	c.req.settledAutoPower = warm.preferredAutoPower
	catalog, err := facts.Load()
	if err != nil {
		t.Fatal(err)
	}
	estimated := c.estimateFuel(fuel, newEnergyEstimates())
	if estimated.err != nil {
		t.Fatal(estimated.err)
	}
	location := c.world[id]
	blocking := 0
	for _, raw := range estimated.plan.RawInputs {
		if raw.ItemID == criticalPhotonID || raw.RatePerMinute <= 0 {
			continue
		}
		if blocking == 0 && raw.ItemID != coalItemID {
			blocking = raw.ItemID
		}
		location.planet.Resources = append(location.planet.Resources, Resource{ItemID: raw.ItemID, Kind: "solid",
			CapacityPerMinute: 1e6, UnitRatePerMinute: 360})
	}
	if blocking == 0 {
		t.Fatalf("燃料对照须包含一个非煤必需原料：%v", estimated.plan.RawInputs)
	}
	if have, err := c.chooseEnergy(location, load, catalog); err != nil || have.FacilityID != furnace || have.PowerMW < load || have.FuelRatePerMinute <= 0 {
		t.Fatalf("新档真实燃料足够时应沿用原电源：%+v，%v", have, err)
	}
	c.sourceLimits = map[resourceSite]float64{{id, blocking}: 0}
	if have, err := c.chooseEnergy(location, load, catalog); err == nil || have.Count != 0 || !strings.Contains(err.Error(), "固定选址格网") {
		t.Fatalf("矿限切掉实际燃料，旧炉不能继续承诺、风机仍须拒绝：%+v，%v", have, err)
	}
	c.req.Energy.AllowedFacilityIDs = append(c.req.Energy.AllowedFacilityIDs, 2204)
	location.planet.Resources = append(location.planet.Resources, Resource{ItemID: coalItemID, Kind: "solid", CapacityPerMinute: 1e6, UnitRatePerMinute: 360})
	if have, err := c.chooseEnergy(location, load, catalog); err != nil || have.FacilityID != 2204 || have.PowerMW < load {
		t.Fatalf("替代电源燃料仍足时保留原自动后备：%+v，%v", have, err)
	}
}
