package industryplan

import (
	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/helper/quant"
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
)

const coalItemID = 1006
const thermalFacilityID = 2204

// estimatedFactoryDronePower 以本星采集及产出、厂内配送和装船中转的净额预估用电。
// 使用原版每次满载往返的耗能；直连、外运、实际塔位及充电档位由后续实物核验结算。
func estimatedFactoryDronePower(site *location, cargo int, exportRelay bool) float64 {
	if cargo <= 0 || len(site.plan.Plan.Productions) == 0 {
		return 0
	}
	supplied, used := factoryLocalFreight(site, exportRelay)
	var local float64
	for _, id := range slices.Sorted(maps.Keys(used)) {
		local += min(used[id], supplied[id])
	}
	return forecastDroneMW(site.planet, local, cargo)
}

// factoryLocalFreight 职责：按货物计本星供需；使用：本地配送与返工用电试算；边界：不把进口和已在航线计过的派船视作本地供给。
func factoryLocalFreight(site *location, exportRelay bool) (supplied, used map[int]float64) {
	supplied, used = map[int]float64{}, map[int]float64{}
	for _, mine := range site.plan.Mines {
		supplied[mine.ItemID] += mine.RatePerMinute
	}
	for _, row := range site.plan.Plan.Productions {
		for _, output := range row.Outputs {
			supplied[output.ItemID] += output.RatePerMinute
		}
		for _, input := range row.Inputs {
			used[input.ItemID] += input.RatePerMinute
		}
	}
	if exportRelay {
		for _, port := range site.plan.Ports {
			// 出口货需从本地供货塔配送到派船塔。抵扣本星同货种供给，避免跨星船运或进料重复计数。
			switch port.Kind {
			case "export", "external-export", "storage", "delivery":
				used[port.ItemID] += port.RatePerMinute
			}
		}
	}
	return supplied, used
}

// forecastDroneMW 按半个半球的典型配送弧长估算满载往返功耗，实际供需塔定位后另算。
func forecastDroneMW(planet Planet, rate float64, cargo int) float64 {
	arc := (planet.dispatchRadius() + 26.2) * math.Pi / 2
	return rate / float64(cargo) * (.8 + .04*arc) / 60
}

// mineRelayPower 为可能需要中转的纯采矿星预留无人机电力。某种固矿的远运船时超过矿机配套塔的船位时，
// 后续派船塔会从带连矿塔取货。按实际外运速率预算，多个目的地共用一次采矿额度。
func (c *candidate) mineRelayPower() map[int64]float64 {
	if !c.estimateExportRelay || c.req.ConstructionDroneCargo <= 0 || c.req.Logistics.VesselsPerStation <= 0 {
		return nil
	}
	type cargoFlow struct{ rate, vessels float64 }
	flows := map[resourceSite]cargoFlow{}
	for _, route := range c.result.Routes {
		if route.VesselLoad <= 0 || len(c.world[route.FromPlanetID].plan.Plan.Productions) > 0 {
			continue
		}
		key := resourceSite{route.FromPlanetID, route.ItemID}
		flow := flows[key]
		flows[key] = cargoFlow{flow.rate + route.RatePerMinute, flow.vessels + route.VesselLoad}
	}
	loads := map[int64]float64{}
	for _, id := range c.ids {
		site := c.world[id]
		var rate float64
		for _, mine := range site.plan.Mines {
			flow := flows[resourceSite{id, mine.ItemID}]
			if mine.FacilityID != 2316 || mine.Count < 1 || flow.rate <= 0 {
				continue
			}
			// 配套塔只能按自己的出带份额直发。同星矿簇的产量不同，总船位够时一座高产矿塔仍可能需要中转。
			busiest := flow.vessels / float64(mine.Count)
			if c.req.ConstructionBeltLevel > 0 && mine.Count > 1 {
				feed := miningUnitWithOutlets(c.req, c.req.ConstructionBeltLevel, mine.FacilityID, min(flow.rate, mine.RatePerMinute))
				busiest = max(busiest, flow.vessels*feed/flow.rate)
			}
			if busiest > float64(c.req.Logistics.VesselsPerStation)+1e-9 {
				rate += min(mine.RatePerMinute, flow.rate)
			}
		}
		if rate > 0 {
			loads[id] = forecastDroneMW(site.planet, rate, c.req.ConstructionDroneCargo)
		}
	}
	return loads
}

// MinimumFactoryInserterMW 按原配方的进出货种与可选档位，核算非堆叠制造设备必须安装的分拣器负荷。
// 研究站共用底层分拣器，分馏塔与采集设备使用原生带口，这些设备交给实物计量。
func MinimumFactoryInserterMW(catalog *facts.Catalog, dataset string, rows []quant.Production, level int) float64 {
	if len(rows) == 0 {
		return 0
	}
	data, err := quant.LoadDataset(dataset)
	if err != nil {
		return 0
	}
	armMW := math.Inf(1)
	for tier := max(1, level); tier <= 4; tier++ {
		item, ok := catalog.Lookup(2010 + tier)
		if !ok || item.Power == nil || item.Power.Work <= 0 {
			return 0
		}
		armMW = min(armMW, float64(item.Power.Work)*.00006)
	}
	if math.IsInf(armMW, 1) {
		return 0
	}
	var total float64
	for _, row := range rows {
		index, ok := data.RecipeByID[row.RecipeID]
		if !ok || row.MachineType == 6 {
			continue
		}
		recipe := data.Recipes[index]
		if recipe.Type >= 1 && recipe.Type <= 5 {
			total += float64(row.MachineCount) * float64(len(recipe.Items)+len(recipe.Results)) * armMW
		}
	}
	return total
}

// estimatedFactoryEquipmentMW 按施工带速和堆叠机位估算辅机用电，为工地的燃料与发电机组报价。
// 使用：常规矿区按一机一塔、制造按每块一塔估算待机。边界：组合工区、配船、接收器及实际塔数由实物复算。
func estimatedFactoryEquipmentMW(ctx context.Context, catalog *facts.Catalog, req Request, site *location, minimumArms float64) float64 {
	if req.ConstructionBeltLevel <= 0 || req.ConstructionInserterLevel <= 0 {
		return minimumArms
	}
	rows := site.plan.Plan.Productions
	towers := len(rows)
	for _, mine := range site.plan.Mines {
		towers += mine.Count
	}
	tower, _ := catalog.Lookup(2104)
	var towerMW float64
	if tower.Power != nil {
		towerMW = float64(towers) * float64(tower.Power.Idle) * .00006
	}
	if len(rows) == 0 {
		return minimumArms + towerMW
	}
	data, err := quant.LoadDataset(req.Quant.Dataset)
	if err != nil {
		return minimumArms + towerMW
	}
	arm, _ := catalog.Lookup(2010 + req.ConstructionInserterLevel)
	coater, _ := catalog.Lookup(2313)
	if arm.Power == nil || coater.Power == nil {
		return minimumArms + towerMW
	}
	cache, _ := ctx.Value(factoryEquipmentKey{}).(*factoryEquipmentCache)
	arms, coaters := cache.accessories(data, rows, req.ConstructionBeltLevel, req.ConstructionInserterLevel)
	return max(minimumArms, float64(arms)*float64(arm.Power.Work)*.00006) + float64(coaters)*float64(coater.Power.Work)*.00006 + towerMW
}

// powerDemand 汇总本星制造、采集与已分配航线的满载派船负荷，物流塔同时充电的上限另列。
func powerDemand(catalog *facts.Catalog, site *location) float64 {
	mw := site.plan.OutboundVesselMW
	for _, production := range site.plan.Plan.Productions {
		if production.Capacity != nil {
			mw += production.Capacity.PowerMW
		} else {
			mw += production.PowerMW
		}
	}
	for _, mine := range site.plan.Mines {
		if item, ok := catalog.Lookup(mine.FacilityID); ok && item.Power != nil {
			draw := float64(mine.Count) * float64(item.Power.Work) * .00006
			if mine.FacilityID == 2316 {
				setting := max(1, mine.FacilityMultiplier)
				draw *= setting * setting
			}
			mw += draw
		}
	}
	return mw
}

// planPower 职责：为已分工产线规划外接电网或原版火电与煤入口；使用：必要工业物料分配之后；边界：不把火电燃料算为用户交付。
func (c *candidate) planPower() error {
	if c.req.Energy.Default.Mode != "" {
		return c.planEnergy()
	}
	catalog, err := facts.Load()
	if err != nil {
		return err
	}
	generator, _ := catalog.Lookup(thermalFacilityID)
	coal, _ := catalog.Lookup(coalItemID)
	if generator.Power == nil || generator.Power.Generation <= 0 || generator.Power.FuelUse <= 0 || coal.HeatValue <= 0 {
		return fmt.Errorf("缺少火电或煤热值的版本原型")
	}
	perGeneratorMW := float64(generator.Power.Generation) * 0.00006
	perGeneratorFuel := float64(generator.Power.FuelUse) * 3600 / float64(coal.HeatValue)
	fuelSites := 0
	for _, id := range c.ids {
		site := c.world[id]
		mw := (powerDemand(catalog, site) + c.storageDemand(id) + c.req.postPowerShipping[id]) * max(1, c.powerMultipliers[id])
		if mw <= 0 {
			continue
		}
		if !c.req.EnablePower || !site.planet.Buildable {
			c.result.External = append(c.result.External, External{PlanetID: id, Kind: "grid-power", PowerMW: mw})
			continue
		}
		count := math.Ceil(mw / perGeneratorMW)
		if !finite(count) || count >= float64(math.MaxInt) {
			return fmt.Errorf("星球 %d 火电规模超出计算范围", id)
		}
		rate := count * perGeneratorFuel
		site.plan.Power = &PowerPlan{FacilityID: thermalFacilityID, FuelItemID: coalItemID, Count: int(count), FuelRatePerMinute: rate, PowerMW: count * perGeneratorMW, RequiredMW: mw}
		site.add(Port{ItemID: coalItemID, Kind: "power-fuel", RatePerMinute: rate})
		if c.req.EnableFuel {
			site.balance[coalItemID] -= rate
		} else {
			site.add(Port{ItemID: coalItemID, Kind: "external", RatePerMinute: rate})
			c.result.External = append(c.result.External, External{PlanetID: id, ItemID: coalItemID, RatePerMinute: rate, Kind: "fuel-input"})
		}
		fuelSites++
	}
	if fuelSites == 0 {
		if c.req.EnableFuel {
			c.result.Warnings = append(c.result.Warnings, "已选择燃料配套，但当前方案没有发电燃料负荷")
		}
		return nil
	}
	if c.req.EnableFuel {
		c.allocate(coalItemID, true, false, true)
	}
	c.result.Warnings = append(c.result.Warnings, "火电按未增产煤和已列机器额定功率设计。塔充电尖峰、启动供电以及独立贴入的电网连接需现场核对")
	return nil
}

// checkGrid 职责：按运力与新增采煤披露额外电力；使用：确定最终路线后；边界：塔充电峰值单列，不计作持续耗电。
func (c *candidate) checkGrid() error {
	catalog, err := facts.Load()
	if err != nil {
		return err
	}
	tower, _ := catalog.Lookup(2104)
	for _, site := range c.result.Planets {
		if site.StationCount > 0 && tower.Power != nil {
			peak := float64(tower.Power.Work) * float64(site.StationCount) * .00006
			c.result.External = append(c.result.External, External{PlanetID: site.PlanetID, Kind: "charging-peak", PowerMW: peak})
		}
		if !c.req.EnablePower || c.world[site.PlanetID].planet.Buildable == false {
			continue
		}
		capacity := 0.0
		if site.Power != nil {
			capacity = site.Power.PowerMW + site.Power.ExternalGridMW
		}
		if deficit := powerDemand(catalog, c.world[site.PlanetID]) - capacity; deficit > 1e-6 {
			c.result.External = append(c.result.External, External{PlanetID: site.PlanetID, Kind: "grid-power", PowerMW: deficit})
		}
	}
	return nil
}
