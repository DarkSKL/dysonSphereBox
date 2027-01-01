package industryplan

import (
	"math"
	"testing"

	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/helper/quant"
)

// TestRepairKeepsOneVerifiedGenerator 核对分工减少一台时的实物、供电和燃料合同，并保留无额外机组的后备。
func TestRepairKeepsOneVerifiedGenerator(t *testing.T) {
	const planet, facility, fuel = 17, 2210, 1803
	req := Request{Preference: "construction", EnablePower: true, EnableFuel: true,
		Energy: EnergySettings{Default: EnergyChoice{Mode: "auto"}, AllowedFacilityIDs: []int{facility}}}
	source := PowerSource{FacilityID: facility, FuelItemID: fuel, Factor: 1, Count: 25, PowerMW: 1800, FuelRatePerMinute: 15}
	book := Result{Planets: []PlanetPlan{{PlanetID: planet, Plan: quant.Result{Productions: []quant.Production{{MachineCount: 32}}}}},
		Actuals: map[int64]PlanetActual{planet: {Power: &PowerPlan{FacilityID: facility, FuelItemID: fuel, Count: source.Count,
			PowerMW: 1800, RequiredMW: 1727.6, Sources: []PowerSource{source}}}}}
	plain := assignment{}
	retained, ok := retainCheckedGenerators(req, plain, book, nil)
	if !ok || len(plain.checkedGenerators) != 0 {
		t.Fatal("实物机组没有作为独立的可回退分工")
	}
	catalog, err := facts.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		load  float64
		input assignment
		want  int
	}{{1700, retained, 25}, {1700, plain, 24}, {1600, retained, 23}, {1810, retained, 26}} {
		c := energyCandidateForTest(t, req, map[int64]float64{planet: test.load})
		c.checkedGenerators = test.input.checkedGenerators
		choice := EnergyChoice{Mode: "auto", FacilityID: facility}
		p, err := c.sourceFor(c.world[planet], choice, test.load, catalog)
		if err != nil {
			t.Fatal(err)
		}
		p = c.sourceWithRetainedMargin(c.world[planet], choice, test.load, catalog, p)
		if p.Count != test.want || p.PowerMW < test.load || math.Abs(p.FuelRatePerMinute-.6*float64(test.want)) > 1e-8 {
			t.Fatalf("真实负荷 %v，机组数预期 %d，实得 %+v", test.load, test.want, p)
		}
	}
	delete(book.Actuals, planet)
	if _, ok := retainCheckedGenerators(req, plain, book, nil); ok {
		t.Fatal("尚未通过的工地不能保留机组")
	}
}

// TestMeasuredPowerRepairRepeatsFuelClosure 用上一轮成功工地的实耗修正供电，核对负荷跨档后新增的机组和燃料口。
func TestMeasuredPowerRepairRepeatsFuelClosure(t *testing.T) {
	const planet, facility, fuel = 17, 2210, 1803
	req := Request{Preference: "construction", EnablePower: true, EnableFuel: true,
		Quant:  quant.Request{Settings: quant.Settings{MineralizeList: map[string]bool{"反物质燃料棒": true}}},
		Energy: EnergySettings{Default: EnergyChoice{Mode: "auto"}, AllowedFacilityIDs: []int{facility}}}
	source := PowerSource{FacilityID: facility, FuelItemID: fuel, Factor: 1, Count: 6, PowerMW: 432, FuelRatePerMinute: 3.6}
	measured := PowerPlan{FacilityID: facility, FuelItemID: fuel, Count: 6, PowerMW: 432, RequiredMW: 430, Sources: []PowerSource{source}}
	estimate := measured
	estimate.RequiredMW = 410
	production := quant.Production{MachineCount: 32}
	book := Result{Planets: []PlanetPlan{{PlanetID: planet, BlockIDs: []string{"制造块"}, Power: &estimate, Plan: quant.Result{Productions: []quant.Production{production}}}},
		Actuals: map[int64]PlanetActual{planet: {Power: &measured}}}
	base := assignment{moves: map[string]int64{"制造块": planet}, checkedGenerators: map[int64]PowerSource{planet: source}}
	actualShortage := &PowerLoadError{MeasuredLayout: true, RequiredMW: 500}
	for _, test := range []struct {
		name     string
		cause    error
		optional bool
		count    int
	}{
		{"另一星实装欠电", actualShortage, false, 7},
		{"合同下界", &PowerLoadError{RequiredMW: 500}, false, 6},
		{"同批后星实测", &siteFeedbackBatch{first: &PowerLoadError{RequiredMW: 500}, others: []siteFailure{{planet + 1, actualShortage}}}, false, 7},
		{"同批搬厂", &siteFeedbackBatch{first: actualShortage, factoryCuts: map[int64]int{planet + 1: 0}}, false, 6},
		{"同批换仓", &siteFeedbackBatch{first: actualShortage, storage: resourceSite{planet + 1, 1001}}, false, 6},
		{"同批改矿", &siteFeedbackBatch{first: actualShortage, others: []siteFailure{{planet + 1, &SourcePlacementError{ItemID: 1001}}}}, false, 6},
		{"可选加工原档", actualShortage, true, 6},
	} {
		t.Run(test.name, func(t *testing.T) {
			contract := req
			if test.optional {
				contract.byproductTrial = &byproductTrial{}
			}
			option, changed := retainCheckedGenerators(contract, base, book, test.cause)
			if changed != (test.count == 7) || len(base.powerMultipliers) != 0 {
				t.Fatal("试排应独立保留原有分工与供电估算")
			}
			c := energyCandidateForTest(t, contract, map[int64]float64{planet: 414})
			c.powerMultipliers, c.checkedGenerators = option.powerMultipliers, option.checkedGenerators
			if err := c.planEnergy(); err != nil {
				t.Fatal(err)
			}
			power := c.world[planet].plan.Power
			if power.Count != test.count || math.Abs(power.FuelRatePerMinute-0.6*float64(test.count)) > 1e-8 {
				t.Fatalf("本轮估算414 MW时机组和燃料未重新结算：%+v", power)
			}
			var rate float64
			for _, port := range c.world[planet].plan.Ports {
				if port.Kind == "power-fuel" && port.ItemID == fuel {
					rate += port.RatePerMinute
				}
			}
			if math.Abs(rate-power.FuelRatePerMinute) > 1e-8 {
				t.Fatalf("机组需 %g 燃料/分，合同燃料口计 %g", power.FuelRatePerMinute, rate)
			}
		})
	}
	moved := base
	moved.moves = map[string]int64{"制造块": planet + 1}
	if _, ok := retainCheckedGenerators(req, moved, book, actualShortage); ok {
		t.Fatal("调出制造块的候选仍采用旧工地实耗")
	}
	req.ConstructionInserterLevel = 3
	option, _ := retainCheckedGenerators(req, base, book, actualShortage)
	catalog, err := facts.Load()
	if err != nil {
		t.Fatal(err)
	}
	feed := plannedFuelFeedMW(catalog, source, req.ConstructionInserterLevel)
	if got := (estimate.RequiredMW-feed)*option.powerMultipliers[planet] + feed; feed <= 0 || math.Abs(got-measured.RequiredMW) > 1e-8 {
		t.Fatalf("相同工地以真实燃料辅机功耗回代得到 %.6f MW，实装 %.6f MW", got, measured.RequiredMW)
	}
}

func TestRetainedPowerMargin1302(t *testing.T) {
	const planet, facility, fuel = 1302, 2210, 1803
	const evaluatedMW, measuredMW = 3734.1925689873547, 3746.463
	const capacityMW = 3744.0
	req := Request{EnablePower: true, Energy: EnergySettings{Default: EnergyChoice{Mode: "auto"}, AllowedFacilityIDs: []int{facility}}}
	previous := Result{
		Verified: true,
		Planets:  []PlanetPlan{{PlanetID: planet, Plan: quant.Result{Productions: []quant.Production{{MachineCount: 349}}}}},
		Actuals: map[int64]PlanetActual{planet: {Power: &PowerPlan{
			FacilityID: facility, FuelItemID: fuel, Count: 49, PowerMW: 3528, RequiredMW: 3516,
		}}},
	}
	for _, tc := range []struct {
		name   string
		load   float64
		prior  float64
		count  int
		mode   string
		verify bool
	}{
		{"below", capacityMW - 12 - .001, 3516, 52, "auto", true},
		{"equal", capacityMW - 12, 3516, 52, "auto", true},
		{"above", capacityMW - 12 + .001, 3516, 53, "auto", true},
		{"matched-1302", evaluatedMW, 3516, 53, "auto", true},
		{"at-most-one", evaluatedMW, 3300, 53, "auto", true},
		{"fixed", evaluatedMW, 3516, 52, "fixed", true},
		{"ordinary", evaluatedMW, 3516, 52, "auto", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := req
			request.Energy.Default = EnergyChoice{Mode: tc.mode, FacilityID: facility, FuelItemID: fuel}
			c := energyCandidateForTest(t, request, map[int64]float64{planet: tc.load})
			previous.Actuals[planet].Power.RequiredMW = tc.prior
			previous.Verified = tc.verify
			c.powerMargins = retainedFactoryPowerMargins(request, previous)
			if err := c.planEnergy(); err != nil {
				t.Fatal(err)
			}
			p := c.world[planet].plan.Power
			if p.Count != tc.count || p.RequiredMW != tc.load || p.PowerMW != float64(tc.count*72) ||
				math.Abs(p.FuelRatePerMinute-float64(tc.count)*.6) > 1e-9 {
				t.Fatalf("unexpected power contract: %+v", p)
			}
			if tc.name == "matched-1302" && !(p.PowerMW > measuredMW && capacityMW < measuredMW) {
				t.Fatal("1302 measured construction load must be covered by an additional unit")
			}
			var fuelPort float64
			for _, port := range c.world[planet].plan.Ports {
				if port.Kind == "power-fuel" && port.ItemID == fuel {
					fuelPort += port.RatePerMinute
				}
			}
			if fuelPort != p.FuelRatePerMinute {
				t.Fatalf("fuel port = %g, powered consumption = %g", fuelPort, p.FuelRatePerMinute)
			}
		})
	}
}

func TestRetainedPowerMarginClosesFuelAndMining(t *testing.T) {
	const planet, facility = 101, 2204
	req, profile, err := normalize(Request{
		CenterPlanetID: planet, EnablePower: true, EnableFuel: true,
		Energy: EnergySettings{Default: EnergyChoice{Mode: "auto"}, AllowedFacilityIDs: []int{facility}},
		Quant:  quant.Request{Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 240}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	base, err := quant.Solve(ctx, req.Quant)
	if err != nil {
		t.Fatal(err)
	}
	p := Planet{ID: planet, StarID: 1, Buildable: true, ResourcesKnown: true,
		Resources: []Resource{{ItemID: 1001, Kind: "solid", Count: 500}, {ItemID: coalItemID, Kind: "solid", Count: 500}}}
	world := World{Planets: []Planet{p}}
	planets := map[int64]Planet{planet: p}
	ids := []int64{planet}
	quantifier := fuelQuantifier{request: req.Quant}
	policy := assignment{center: planet, retainedWorksites: true}
	run := func(policy assignment) PlanetPlan {
		out := quantifier.evaluateEnergy(ctx, req, base, world, planets, ids, ids, profile, policy, func(Progress) {})
		if len(out.Planets) != 1 || out.Planets[0].Power == nil || hasExternalKind(out, "fuel-input") {
			t.Fatalf("did not close real fuel allocation: %s %v", out.Status, out.Warnings)
		}
		if len(out.EnergyNeeds) != 1 || out.EnergyNeeds[0].RatePerMinute != out.Planets[0].Power.FuelRatePerMinute {
			t.Fatalf("energy closure did not carry actual fuel: %v", out.EnergyNeeds)
		}
		return out.Planets[0]
	}
	plain := run(policy)
	policy.powerMargins = map[resourceSite]retainedPowerMargin{{planet, facility}: {fuelID: coalItemID, mw: 100}}
	reserved := run(policy)
	if reserved.Power.Count <= plain.Power.Count || reserved.Power.RequiredMW >= reserved.Power.PowerMW ||
		reserved.Power.FuelRatePerMinute <= plain.Power.FuelRatePerMinute {
		t.Fatalf("reserve did not propagate through source sizing: ordinary %+v; reserve %+v", plain.Power, reserved.Power)
	}
	var mined, consumed float64
	for _, mine := range reserved.Mines {
		if mine.ItemID == coalItemID {
			mined += mine.RatePerMinute
		}
	}
	for _, port := range reserved.Ports {
		if port.Kind == "power-fuel" && port.ItemID == coalItemID {
			consumed += port.RatePerMinute
		}
	}
	if math.Abs(mined-consumed) > 1e-6 || consumed != reserved.Power.FuelRatePerMinute {
		t.Fatalf("reserve not supported by mining and fuel ports: mined %g consumed %g", mined, consumed)
	}
}

// TestRetainedAuxiliaryLoad 以上档工地拆出辅机实耗，再按本档制造与货运选择机组，核对剩余工序和燃料。
func TestRetainedAuxiliaryLoad(t *testing.T) {
	const planet, facility, fuel = 301, 2210, 1803
	req := Request{EnablePower: true, Energy: EnergySettings{
		Default: EnergyChoice{Mode: "auto"}, AllowedFacilityIDs: []int{facility},
	}}
	source := PowerSource{FacilityID: facility, FuelItemID: fuel, Count: 14, PowerMW: 1008}
	old := PlanetPlan{PlanetID: planet, OutboundVesselMW: 100, Plan: quant.Result{
		MachineCount: 10, Productions: []quant.Production{{MachineCount: 10, PowerMW: 600}},
	}, Power: &PowerPlan{FacilityID: facility}}
	prior := Result{Verified: true, Planets: []PlanetPlan{old}, Actuals: map[int64]PlanetActual{
		planet: {Power: &PowerPlan{Sources: []PowerSource{source}, FacilityID: facility, FuelItemID: fuel, Count: 14, PowerMW: 1008, RequiredMW: 1000}},
	}}
	for _, tc := range []struct {
		name                 string
		machines, wantUnits  int
		factory, ships, late float64
	}{
		{"保持机台重算出船", 10, 17, 650, 170, 30},
		{"工序减半", 5, 8, 325, 85, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := energyCandidateForTest(t, req, map[int64]float64{planet: tc.factory})
			site := c.world[planet]
			site.plan.Plan.MachineCount = tc.machines
			site.plan.OutboundVesselMW = tc.ships
			c.req.postPowerShipping = map[int64]float64{planet: tc.late}
			c.powerMargins = retainedFactoryPowerMargins(req, prior)
			if err := c.planEnergy(); err != nil {
				t.Fatal(err)
			}
			p := site.plan.Power
			ordinaryLoad := tc.factory + tc.ships + tc.late + float64(tc.machines)*.054
			if p.Count != tc.wantUnits || math.Abs(p.RequiredMW-ordinaryLoad) > 1e-9 ||
				math.Abs(p.FuelRatePerMinute-float64(tc.wantUnits)*.6) > 1e-9 {
				t.Fatalf("机组、需求或燃料未随新合同重算：%+v", p)
			}
		})
	}
}
