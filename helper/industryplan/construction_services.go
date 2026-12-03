package industryplan

// 文件职责：以生成前即可核实的电源需求和仓储槽数比较大单分工；边界：容量由最终逐星施工确认。

import "DysonSphereBox/helper/transport"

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
	if req.StoragePlanetID != 0 || !enabled(req.EnableStorage, true) || req.Preference != "construction" {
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
		for _, port := range warehouse.Ports {
			if port.Kind != "storage" || port.StorageItems <= 0 {
				continue
			}
			over := 1 + (port.StorageItems-1)/perTower - max(1, warehouse.StationCount)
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
