package industryplan

// 文件职责：为自动单仓选择并修复仓星；使用：大宗余料的分工和仓位退件；边界：显式仓与分仓不改变，实际塔位仍须整星复核。

import (
	"cmp"
	"errors"
	"maps"
	"math"

	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
)

// autoWarehouseSlots 职责：标识值得独立选址的大宗仓；使用：初排；边界：轻载保持原地入仓，阈值不作为地形上限。
const autoWarehouseSlots = 64

// warehouseCheckPriority 职责：在待建大仓前核对工作量较小的独立采矿电源；使用：串行补电复核。
// 边界：先收矿星的实装负荷供迁仓一起报价，仓库仍要先于制造工区施工。
func warehouseCheckPriority(site PlanetPlan, warehouse int64, warehouseWork int) int {
	if site.PlanetID == warehouse {
		return 1
	}
	if len(site.Mines) > 0 && len(site.Plan.Productions) == 0 && site.Photons == nil &&
		site.Power != nil && site.Power.Count > 0 && layoutWork(site) < warehouseWork {
		return 0
	}
	return 2
}

// selectWarehouse 职责：按仓储合同、已知陆地与分工负荷挑选仓星；使用：同轮物料分配前；边界：原版塔位及新航路由正式施工证实。
func (c *candidate) selectWarehouse(base quant.Result, buildable []int64, policy assignment) {
	c.storage = c.req.StoragePlanetID
	if c.storage != 0 {
		return
	}
	c.storage = c.center
	maxSurplus := 0.0
	for _, id := range buildable {
		total := 0.0
		for _, item := range base.Leftovers {
			total += math.Max(0, math.Min(item.RatePerMinute, c.world[id].balance[item.ItemID]))
		}
		if total > maxSurplus {
			c.storage, maxSurplus = id, total
		}
	}
	if len(base.Leftovers) == 0 || len(buildable) <= 1 || policy.retainedWorksites ||
		c.req.canDistributeStorage() || !enabled(c.req.EnableStorage, true) || !enabled(c.req.EnableLogistics, true) {
		return
	}
	capacity, err := transport.StationItemCapacity(2104)
	if err != nil || capacity <= 0 {
		return
	}
	var slots float64
	for _, item := range base.Leftovers {
		slots += math.Ceil(item.RatePerMinute * c.req.StorageMinutes / float64(capacity))
	}
	if !finite(slots) || slots > float64(math.MaxInt) || slots < autoWarehouseSlots && len(policy.warehouseAvoid) == 0 {
		return
	}
	if len(base.ByproductTargets) == 0 && len(policy.warehouseAvoid) == 0 {
		// 普通余料先实摆原产地的集中仓，避免为已经放得下的货物增开航线。
		c.result.autoWarehouseID = c.storage
		return
	}
	catalog, err := facts.Load()
	if err != nil {
		return
	}
	tower, ok := catalog.Lookup(2104)
	if !ok || tower.Power == nil {
		return
	}
	idlePerTower := float64(tower.Power.Idle) * .00006
	kinds, _ := transport.StationItemKindLimit(2104)
	// 规划未写入实际补给参数，保守地留一槽给翘曲器。最终装配按已知参数和实物校电。
	usableSlots := max(1, kinds-1)
	origin := c.world[c.storage].planet
	best, grade, nearest := int64(0), math.MaxInt, math.Inf(1)
	bestTowers := math.MaxInt
	var idle float64
	for _, id := range buildable {
		site := c.world[id]
		if policy.warehouseAvoid[id] {
			continue
		}
		towers := warehouseTowerBudget(site, base.Leftovers, c.req.StorageMinutes, capacity, usableSlots)
		demand := float64(towers) * idlePerTower
		if !c.warehouseConnection(origin, site.planet, base.Leftovers, demand) {
			continue
		}
		rank := 0
		if !site.planet.DrySurface && policy.factoryLand[id] < .8 {
			rank += 2
		}
		if site.planet.HasFactory || policy.fullFactories[id] {
			rank += 4
		}
		// 已选几百台机器的工地容易撞到同一纬区，不以没有保存中的工厂就断言空间充足。
		if site.plan.Plan.MachineCount > max(64, int(slots)) {
			rank += 4
		}
		dist := distance(origin, site.planet)
		// 同等地形和工区负荷下先选能少放塔的工地，然后比较航程。
		if cmp.Or(cmp.Compare(rank, grade), cmp.Compare(towers, bestTowers),
			cmp.Compare(dist, nearest), cmp.Compare(id, best)) < 0 {
			best, grade, bestTowers, nearest, idle = id, rank, towers, dist, demand
		}
	}
	if best != 0 {
		c.storage, c.result.autoWarehouseID, c.warehouseIdleMW = best, best, idle
		c.world[best].plan.PackStorage = true
	}
}

// warehouseConnection 职责：排除已知禁运或电源条件不成立的仓址；使用：试排排序；边界：全量船时、电网和塔位仍照原合同检查。
func (c *candidate) warehouseConnection(origin, host Planet, leftovers []quant.ItemRate, idle float64) bool {
	if c.req.EnablePower {
		choice := c.req.energyChoice(host.ID)
		switch choice.Mode {
		case "grid":
			if choice.GridCapacityMW < idle {
				return false
			}
		case "fixed":
			if choice.FacilityID == 2203 && host.WindFactor <= 0 || choice.FacilityID == 2213 && !host.Lava {
				return false
			}
		}
	}
	if origin.ID == host.ID {
		return true
	}
	if _, _, _, err := c.profile.VesselDispatch(distance(origin, host), origin.dispatchRadius(), host.dispatchRadius()); err != nil {
		return false
	}
	if c.remoteRules != nil {
		for _, item := range leftovers {
			if !significant(c.world[origin.ID].balance[item.ItemID]) {
				continue
			}
			if _, banned := c.remoteRules(origin.ID, host.ID, int64(item.ItemID)); banned {
				return false
			}
		}
	}
	return true
}

// storageDemand 职责：预留自动仓最低待机功率；使用：电源与燃料闭合；边界：不把物流塔充电峰值当作持续能耗。
func (c *candidate) storageDemand(id int64) float64 {
	if id == c.storage {
		return c.warehouseIdleMW
	}
	return 0
}

// reviseAutomaticWarehouse 职责：只换已退件的自动单仓，同时保留现有制造分工；使用：真实仓位反馈；
// 边界：不覆盖明确指定仓星，不将单仓拆散，普通分工和其他修复仍可继续。
func reviseAutomaticWarehouse(req Request, policy assignment, previous Result, badSite int64, cause error) (assignment, bool) {
	if req.StoragePlanetID != 0 || req.canDistributeStorage() ||
		!enabled(req.EnableStorage, true) || !enabled(req.EnableLogistics, true) || policy.retainedWorksites ||
		previous.StoragePlanetID == 0 || badSite != previous.StoragePlanetID || len(policy.warehouseAvoid) >= 3 {
		return policy, false
	}
	var storage *StorageSiteError
	if !errors.As(cause, &storage) || storage.MissingStations <= 0 {
		// 已优先核验的普通重仓可能先卡在电厂和燃料带，其库存还没轮到落位。
		var power *PowerSiteError
		if previous.autoWarehouseID != badSite || len(previous.Plan.ByproductTargets) > 0 || !errors.As(cause, &power) {
			return policy, false
		}
	}
	policy.warehouseAvoid = maps.Clone(policy.warehouseAvoid)
	if policy.warehouseAvoid == nil {
		policy.warehouseAvoid = map[int64]bool{}
	}
	policy.warehouseAvoid[badSite] = true
	policy.moves = policy.fixedBlockMoves(previous)
	return policy, true
}

// preferAutomaticWarehouseWithPower 职责：在自动迁仓报价中带回同批其它星已经实测的欠电。
// 使用：迁仓的第一份可选报价；边界：未落位、估算及换厂测值不转用，旧迁仓仍可独立核验。
func preferAutomaticWarehouseWithPower(policy assignment, previous Result, cause error, tried map[string]bool, quote func(assignment) Result) (evaluated, bool) {
	var batch *siteFeedbackBatch
	if !errors.As(cause, &batch) {
		return evaluated{}, false
	}
	var measured []siteFailure
	for _, failure := range batch.others {
		load := measuredEarlyLoad(failure.err)
		if load == nil {
			continue
		}
		for _, site := range previous.Planets {
			if site.PlanetID == failure.planetID && site.PlanetID != previous.StoragePlanetID {
				if next, ok := policy.withMeasuredPower(site, load.RequiredMW); ok {
					policy, measured = next, append(measured, failure)
				}
				break
			}
		}
	}
	if len(measured) == 0 {
		return evaluated{}, false
	}
	// 先在原分工上重算仓址与全部燃料、物流。仅接受确实补到实测额定负荷的独立报价。
	book := quote(policy)
	id := book.autoWarehouseID
	if id == 0 || policy.warehouseAvoid[id] || book.StoragePlanetID != id ||
		(book.Status != "ready" && book.Status != "conditional") || tried[policy.searchFingerprint(book)] ||
		!supportsEarlyPowerQuote(previous, book, measured) {
		return evaluated{}, false
	}
	return evaluated{result: book, policy: policy}, true
}

// warehouseTowerBudget 职责：用各品种的仓储合同预估原版塔及待机数量；使用：自动仓选址；
// 边界：已知本地生产、用料、交付或补给的品种按单独库存估算，其余端口与实物仍须核验。
func warehouseTowerBudget(site *location, leftovers []quant.ItemRate, minutes float64, capacity, usableSlots int) int {
	var combined, largest, independent int
	for _, item := range leftovers {
		count := int(math.Ceil(item.RatePerMinute * minutes / float64(capacity)))
		pure := item.ItemID != 1210 && !significant(math.Abs(site.balance[item.ItemID]))
		for _, port := range site.plan.Ports {
			if port.ItemID == item.ItemID {
				pure = false
				break
			}
		}
		for _, production := range site.plan.Plan.Productions {
			if recipeItemRate(production.Inputs, item.ItemID) > 0 || recipeItemRate(production.Outputs, item.ItemID) > 0 {
				pure = false
				break
			}
		}
		if pure {
			combined += count
			largest = max(largest, count)
		} else {
			independent += count
		}
	}
	return independent + transport.WarehouseTowerCount(combined, largest, usableSlots)
}
