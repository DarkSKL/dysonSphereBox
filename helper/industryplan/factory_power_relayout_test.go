package industryplan

// 文件职责：验证同工区补电试价与原报价的差异。使用：供电定向回归；边界：实际星球布局由独立单星回放核验。

import (
	"errors"
	"math"
	"testing"

	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/helper/quant"
)

// TestFactoryPowerRelayoutQuote 职责：核验未飞过的支路跨机组额定时会增加一台；使用：重算本地配送的同工区返工；边界：迁厂、已配送及余量足够仍按原价。
func TestFactoryPowerRelayoutQuote(t *testing.T) {
	const id, product, fuel, facility = 101, 1101, 1803, 2210
	catalog, err := facts.Load()
	if err != nil {
		t.Fatal(err)
	}
	req := Request{Preference: "construction", EnablePower: true, EnableFuel: true, ConstructionDroneCargo: 70, ConstructionInserterLevel: 1,
		Quant:  quant.Request{Settings: quant.Settings{MineralizeList: map[string]bool{"反物质燃料棒": true}}},
		Energy: EnergySettings{Default: EnergyChoice{Mode: "auto"}, AllowedFacilityIDs: []int{facility}}}
	source := PowerSource{FacilityID: facility, FuelItemID: fuel, Factor: 1, Count: 10, PowerMW: 720, FuelRatePerMinute: 6}
	oldPower := PowerPlan{FacilityID: facility, FuelItemID: fuel, Count: source.Count, PowerMW: source.PowerMW,
		RequiredMW: 716.9, FuelRatePerMinute: source.FuelRatePerMinute, Sources: []PowerSource{source}}
	flow := []quant.ItemRate{{ItemID: product, RatePerMinute: 2400}}
	oldSite := PlanetPlan{PlanetID: id, OutboundVesselMW: 100, BlockIDs: []string{"制料", "用料"}, Power: &oldPower,
		Plan: quant.Result{MachineCount: 2, Productions: []quant.Production{
			{MachineCount: 1, PowerMW: 300, Outputs: flow}, {MachineCount: 1, PowerMW: 300, Inputs: flow},
		}}}
	plain := assignment{moves: map[string]int64{"制料": id, "用料": id}, checkedGenerators: map[int64]PowerSource{id: source}}
	shortage := &PowerLoadError{RequiredMW: 95, MeasuredLayout: true, Err: errors.New("同批另一工地实装缺电")}
	for _, tc := range []struct {
		name             string
		previousAir      []quant.ItemRate
		shipping         float64
		moved, noReceipt bool
		want             int
	}{
		{name: "新派船仍用单独功率账，并给不同塔对多试一台", shipping: 101, want: 11},
		{name: "该货已经走无人机，不重复加负荷", previousAir: flow, shipping: 101, want: 10},
		{name: "新派船少用电时仍只按原数量建造", shipping: 92, want: 10},
		{name: "燃料重算挪走一块制造时不用旧辅机", shipping: 101, moved: true, want: 10},
		{name: "缺少实摆燃料辅机回执时不用旧辅机", shipping: 101, noReceipt: true, want: 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fact := PlanetActual{Power: &oldPower, FuelFeedMW: .9, LocalFreight: append([]quant.ItemRate{}, tc.previousAir...)}
			if tc.noReceipt {
				fact.FuelFeedMW = 0
			}
			previous := Result{Planets: []PlanetPlan{oldSite}, Actuals: map[int64]PlanetActual{id: fact}}
			alternate, ok := withFactoryRelayoutPower(req, plain, previous, shortage)
			if ok == tc.noReceipt || len(plain.relayoutPower) != 0 {
				t.Fatalf("原报价被改或缺少可用实测: %t", ok)
			}
			charge := func(policy assignment) *PowerPlan {
				c := energyCandidateForTest(t, req, map[int64]float64{id: 1})
				c.storage = previous.StoragePlanetID
				c.checkedGenerators, c.relayoutPower = policy.checkedGenerators, policy.relayoutPower
				site := c.world[id]
				site.plan = oldSite
				site.plan.OutboundVesselMW, site.plan.Power = tc.shipping, nil
				if tc.moved {
					site.plan.BlockIDs = []string{"制料", "异址迁入"}
				}
				if err := c.planEnergy(); err != nil {
					t.Fatal(err)
				}
				p := site.plan.Power
				if len(c.result.EnergyNeeds) != 1 || math.Abs(c.result.EnergyNeeds[0].RatePerMinute-float64(p.Count)*.6) > 1e-7 ||
					len(site.plan.Ports) != 1 || site.plan.Ports[0].Kind != "power-fuel" || site.plan.Ports[0].RatePerMinute != p.FuelRatePerMinute {
					t.Fatalf("新台数未闭合到燃料目标与实际用料端口: %+v, %v", p, site.plan.Ports)
				}
				return p
			}
			base, reserve := charge(plain), charge(alternate)
			if base.Count != 10 || reserve.Count != tc.want || reserve.PowerMW < reserve.RequiredMW ||
				math.Abs(reserve.RequiredMW-base.RequiredMW-plannedFuelFeedMW(catalog, reserve.Sources[0], req.ConstructionInserterLevel)+
					plannedFuelFeedMW(catalog, base.Sources[0], req.ConstructionInserterLevel)) > 1e-8 {
				t.Fatalf("原报价或者设备、用电和燃料合同不匹配: 原 %+v，新 %+v", base, reserve)
			}
		})
	}
}
