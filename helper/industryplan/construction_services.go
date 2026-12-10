package industryplan

// 文件职责：以生成前即可核实的电源需求和仓储槽数比较大单分工；边界：容量由最终逐星施工确认。

import (
	"DysonSphereBox/helper/transport"
	"errors"
)

// makesStorageItem 核对指定星上是否实际制造该种余料。
func makesStorageItem(site PlanetPlan, item int) bool {
	for _, row := range site.Plan.Productions {
		for _, out := range row.Outputs {
			if out.ItemID == item && out.RatePerMinute > 0 {
				return true
			}
		}
	}
	return false
}

// excessWarehouseItem 查找需要从制造星专程运入、同种余料槽超过规划塔数的自动仓。
func excessWarehouseItem(req Request, r Result) int {
	return excessWarehouseItemOn(req, r, 0, 0)
}

// excessWarehouseItemOn 选择有跨星运入的自产余料。若实摆已经缺少该物品的仓位，无需再用规划塔数预估空地。
func excessWarehouseItemOn(req Request, r Result, onlyPlanet int64, measuredItem int) int {
	if !req.canDistributeStorage() || req.Preference != "construction" {
		return 0
	}
	perTower, err := transport.StationItemCapacity(2104)
	if err != nil || perTower <= 0 {
		return 0
	}
	origins := make(map[int64]PlanetPlan, len(r.Planets))
	for _, site := range r.Planets {
		origins[site.PlanetID] = site
	}
	item, excess := 0, 0
	for _, warehouse := range r.Planets {
		if onlyPlanet != 0 && warehouse.PlanetID != onlyPlanet {
			continue
		}
		for _, port := range warehouse.Ports {
			if port.Kind != "storage" || port.StorageItems <= 0 || measuredItem != 0 && port.ItemID != measuredItem {
				continue
			}
			over := 1 + (port.StorageItems-1)/perTower - max(1, warehouse.StationCount)
			if measuredItem != 0 {
				over = max(1, over)
			}
			if over <= 0 || over < excess || over == excess && port.ItemID >= item {
				continue
			}
			for _, supply := range warehouse.Ports {
				if supply.Kind == "import" && supply.ItemID == port.ItemID && supply.RatePerMinute > 0 && supply.PeerPlanetID != warehouse.PlanetID && makesStorageItem(origins[supply.PeerPlanetID], port.ItemID) {
					item, excess = port.ItemID, over
					break
				}
			}
		}
	}
	return item
}

// StorageSiteError 回传实摆失败的仓储品种。使用：为自动仓尝试在生产星保留该余料；边界：纯交付塔不足不产生该反馈。
type StorageSiteError struct {
	ItemID          int   // 需要剩余库存的物品。
	MissingStations int   // 实摆缺少的塔位，供可选加工估算缩量，零表示没有实测数。
	Err             error // 逐星施工对落点及缺塔数的原始诊断。
}

// Error 保留玩家可以定位的施工信息。
func (e *StorageSiteError) Error() string { return e.Err.Error() }

// Unwrap 让原有施工错误分类和位置提示继续使用实际错误。
func (e *StorageSiteError) Unwrap() error { return e.Err }

// repairWarehousePowerSite 为放不下电源或仓储塔的集中自动仓试用各制造星自产余料仓。指定仓、制造位置与目标保持原合同，转运、库存和供电重新实摆。
func repairWarehousePowerSite(req Request, policy assignment, book Result, planetID int64, cause error) (assignment, bool) {
	var space *PowerSiteError
	var storage *StorageSiteError
	if policy.retainedWorksites || policy.localSurplusItem != 0 || !errors.As(cause, &space) && !errors.As(cause, &storage) {
		return policy, false
	}
	measuredItem := 0
	if storage != nil {
		measuredItem = storage.ItemID
	}
	item := excessWarehouseItemOn(req, book, planetID, measuredItem)
	if item == 0 {
		return policy, false
	}
	policy.localSurplusItem = item
	policy.moves = policy.fixedBlockMoves(book)
	return policy, true
}

// repairWarehouseBatch 在同一份分工内兼顾仓位、制造后缀与实测负荷。原首星修复仍可单独尝试，联合方案须按新物流再次施工。
func repairWarehouseBatch(req Request, policy assignment, book Result, batch *siteFeedbackBatch, planets map[int64]Planet, buildable []int64) (assignment, bool) {
	if batch.storage.planetID == 0 || policy.retainedWorksites || policy.localSurplusItem != 0 {
		return policy, false
	}
	item := excessWarehouseItemOn(req, book, batch.storage.planetID, batch.storage.itemID)
	if item == 0 {
		return policy, false
	}
	next, moved := repairFactoryWorksites(policy, book, batch, planets, buildable)
	if !moved {
		next.moves = policy.fixedBlockMoves(book)
		for _, site := range book.Planets {
			if required, found := batch.factoryPower[site.PlanetID]; found {
				next, _ = next.withMeasuredPower(site, required)
			}
		}
	}
	next.localSurplusItem = item
	return next, true
}

// peakConstructionServices 统计每星规划的供电机组数及单种余料的原版塔槽下界。
func peakConstructionServices(r Result) (gens, slots int) {
	capacity, _ := transport.StationItemCapacity(2104)
	for _, site := range r.Planets {
		if site.Power != nil {
			gens = max(gens, site.Power.Count)
		}
		for _, p := range site.Ports {
			if p.Kind == "storage" && p.StorageItems > 0 && capacity > 0 {
				slots = max(slots, 1+(p.StorageItems-1)/capacity)
			}
		}
	}
	return
}

// improvesConstructionServices 要求当前设置可行、建设星数不增，并确实降低最拥挤星的机组或同品仓位。
func improvesConstructionServices(prev, next Result) bool {
	if len(next.Planets) == 0 || len(next.Planets) > len(prev.Planets) || (next.Status != "ready" && next.Status != "conditional") || rank(next.Status) > rank(prev.Status) {
		return false
	}
	ag, as := peakConstructionServices(prev)
	bg, bs := peakConstructionServices(next)
	return bg <= ag && bs <= as && (bg < ag || bs < as)
}
