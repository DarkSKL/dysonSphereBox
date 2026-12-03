package industryplan

import (
	"math"
	"testing"

	"DysonSphereBox/helper/quant"
)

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
