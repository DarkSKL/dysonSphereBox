package planet

// 文件职责：在跨星制造前核算不可省去的用电；使用：判断当前整份供电合同；边界：补电后仍需按实图核验。

import (
	"fmt"

	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/helper/industryplan"
)

// SourceLoad 职责：记录已落位采集和接收设施的负荷及星际塔数量；使用：同一采集布局可复用；边界：制造、发船和后续物流设备另计。
type SourceLoad struct {
	mw     float64
	towers int
}

// measuredSourceLoad 职责：量测已放置实体；使用：制造前；边界：在相同存档、设备及采集前缀下复用，不混入后续合同负荷。
func measuredSourceLoad(req Request) SourceLoad {
	catalog, err := facts.Load()
	if err != nil {
		return SourceLoad{}
	}
	load := SourceLoad{mw: actualElectricalDemand(req, industryplan.PlanetPlan{}, catalog)}
	for _, object := range req.Objects {
		if object.Building.ItemID == 2104 && object.Building.RecipeID <= 0 {
			load.towers++
		}
	}
	return load
}

// bounds 职责：合计当前合同的必装设备负荷与供给上界；使用：布局前判定欠电；边界：备选构型、地形、配送及实装空间不在此推断。
func (load SourceLoad) bounds(plan industryplan.PlanetPlan, inserter int) (floor, supply float64) {
	power := plan.Power
	if power == nil || power.PowerMW <= 0 || len(plan.Plan.Productions) == 0 {
		return 0, 0
	}
	catalog, err := facts.Load()
	if err != nil {
		return 0, 0
	}
	floor = load.mw + actualElectricalDemand(Request{}, plan, catalog)
	floor += industryplan.MinimumFactoryInserterMW(catalog, plan.Plan.Dataset, plan.Plan.Productions, inserter)
	supply = power.PowerMW + power.ExternalGridMW

	// fuelContract 对应实装燃料支路。老合同的额定机组容量可能大于其写入的 MW。
	facility, fuel, count := fuelContract(power)
	var fuelTowers int
	if count > 0 {
		generator, _ := catalog.Lookup(facility)
		fuelItem, _ := catalog.Lookup(fuel)
		if rated, _, err := fuelGeneratorRating(generator, fuelItem); err == nil {
			supply = max(supply, rated*float64(count)+power.ExternalGridMW)
			// 不论每塔带几台机组，每台都需要当前档位的一把燃料分拣器。
			arm, _ := catalog.Lookup(2010 + fuelSorterLevel(inserter))
			if arm.Power != nil && arm.Power.Work > 0 {
				floor += float64(arm.Power.Work) * .00006 * float64(count)
			}
			fuelTowers = 1 + (count-1)/maxFuelBatchSize
		}
	}
	// 燃料塔可以计入总站数。同一座塔的待机负荷只计算一次；已落位的塔已经计入 load.mw。
	if tower, _ := catalog.Lookup(2104); tower.Power != nil && tower.Power.Idle > 0 {
		missing := max(fuelTowers, plan.StationCount-load.towers)
		floor += float64(missing) * float64(tower.Power.Idle) * .00006
	}
	return floor, supply
}

// fuelContract 职责：读取当前合同实装的燃料机组；使用：最低负荷核算；边界：混合合同与 appendEnergy 一样只装配最后一个燃料电源。
func fuelContract(power *industryplan.PowerPlan) (facility, fuel, count int) {
	if len(power.Sources) == 0 && power.ExternalGridMW == 0 {
		return power.FacilityID, power.FuelItemID, power.Count
	}
	if source := fuelPowerSource(power); source != nil {
		return source.FacilityID, source.FuelItemID, source.Count
	}
	return 0, 0, 0
}

// shortfall 职责：给出确定欠电时的负荷下界；使用：制造先查已可实放的前缀；边界：功率足够时仍回到实装复核。
func (load SourceLoad) shortfall(plan industryplan.PlanetPlan, inserter int) float64 {
	floor, supply := load.bounds(plan, inserter)
	if floor > supply+1e-6 {
		return floor
	}
	return 0
}

// CheckManufacturingPower 职责：在制造前排除当前可迁星的欠电合同；使用：采集预检或整星装配；边界：恢复完整搜索时仍允许先实放制造前缀。
func (load SourceLoad) CheckManufacturingPower(plan industryplan.PlanetPlan, inserter int) error {
	if plan.CanRelocate && !plan.SinglePlanet {
		if floor, supply := load.bounds(plan, inserter); floor > supply+1e-6 {
			return &industryplan.PowerLoadError{RequiredMW: floor, Err: &Error{
				PlanetID: plan.PlanetID, Code: "PLANET_POWER", Message: fmt.Sprintf("已落位设施与合同必装设备的负荷下限 %.3f MW 超出供给 %.3f MW", floor, supply),
			}}
		}
	}
	return nil
}
