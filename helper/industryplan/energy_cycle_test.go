package industryplan

import (
	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/helper/quant"
	"testing"
)

// TestCycleFuelFloorOnlyForFluctuatingPlant 核对恒定、曾换电源或中途退出的星球不会被锁定。
func TestCycleFuelFloorOnlyForFluctuatingPlant(t *testing.T) {
	loop := fuelPlantCycle{steps: 2, levels: map[int64]fuelPlantRange{}}
	for id, series := range map[int64][]PowerSource{
		101: {{FacilityID: 2210, Count: 7}, {FacilityID: 2210, Count: 9}},
		102: {{FacilityID: 2210, Count: 4}, {FacilityID: 2210, Count: 4}},
		103: {{FacilityID: 2211, Count: 9}, {FacilityID: 2204, Count: 13}},
		104: {{FacilityID: 2211, Count: 3}},
		105: {{FacilityID: 2208, Count: 7}, {FacilityID: 2208, Count: 9}},
	} {
		for _, v := range series {
			loop.observe(id, v)
		}
	}
	f := loop.floors()
	if len(f) != 1 || f[resourceSite{101, 2210}] != 9 {
		t.Fatalf("不正确的机组下限 %+v", f)
	}
}

// TestCycleFuelFloorBillsAllPlants 核对保留的机组计入燃料、额定功率和已实查场地上限，显式电源独立结算。
func TestCycleFuelFloorBillsAllPlants(t *testing.T) {
	const id int64 = 901
	req := Request{EnablePower: true, Energy: EnergySettings{Default: EnergyChoice{Mode: "auto"}, AllowedFacilityIDs: []int{2210}}}
	c := energyCandidateForTest(t, req, map[int64]float64{id: 450})
	cat, err := facts.Load()
	if err != nil {
		t.Fatal(err)
	}
	one, err := c.sourceFor(c.world[id], EnergyChoice{Mode: "auto", FacilityID: 2210}, 1, cat)
	if err != nil {
		t.Fatal(err)
	}
	c.req.cyclePlantFloor = map[resourceSite]int{{id, 2210}: 9}
	supply, err := c.chooseEnergy(c.world[id], 450, cat)
	if err != nil || supply.Count != 9 || supply.PowerMW != 9*one.PowerMW || !matchingEnergySupply([]quant.ItemRate{{ItemID: 1803, RatePerMinute: 9 * one.FuelRatePerMinute}}, []quant.ItemRate{{ItemID: supply.FuelItemID, RatePerMinute: supply.FuelRatePerMinute}}) {
		t.Fatalf("增配机组未计足燃料/功率 %+v %v", supply, err)
	}
	c.powerSiteLimits = map[resourceSite]int{{id, 2210}: 8}
	if _, err = c.chooseEnergy(c.world[id], 450, cat); err == nil {
		t.Fatal("循环恢复超出实查场地可放台数")
	}
	chosen, err := c.sourceFor(c.world[id], EnergyChoice{Mode: "fixed", FacilityID: 2210}, 1, cat)
	if err != nil || chosen.Count != 1 {
		t.Fatalf("显式电源被改动 %+v %v", chosen, err)
	}
}
