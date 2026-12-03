package industryworkspace

// 文件职责：保存确定性矿区失败的短前缀证据。
// 使用：同一次 Generate 的只读采集预检；边界：选档、设备设置与施工检查窗口与本次 Generate 一起结束。

import (
	"slices"
	"sync"

	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/industryplan"
)

// sourceMine 保存影响矿机落位的单矿种合同。边界：预计台数、流量目的地和库存不改变矿机的几何搜索。
type sourceMine struct {
	Item, Facility       int
	Rate, Speed, Setting float64
	Export               bool
}

// sourceExportItems 标记以星际出口接驳的矿种与光子；使用：建立实体合同；边界：同类目的地的区别不影响落位。
func sourceExportItems(p industryplan.PlanetPlan) map[int]bool {
	exports := map[int]bool{}
	for _, port := range p.Ports {
		if port.Kind == "export" {
			exports[port.ItemID] = true
		}
	}
	return exports
}

// sourceMiningSites 保留矿种、速率和实际出带模式。使用：精确键和前缀复用共享；边界：任何先行矿种变化均重新预检。
func sourceMiningSites(p industryplan.PlanetPlan, exports map[int]bool) []sourceMine {
	var sites []sourceMine
	for _, mine := range p.Mines {
		sites = append(sites, sourceMine{mine.ItemID, mine.FacilityID, mine.RatePerMinute, mine.SpeedMultiplier, mine.FacilityMultiplier, exports[mine.ItemID]})
	}
	return sites
}

// sourceFailureReceipt 保存终点矿种及完整前序采集合同。使用：在同星上验证另一个请求；边界：仅终点的速率可放宽。
type sourceFailureReceipt struct {
	prefix  []sourceMine
	failure *planet.MiningFailureRange
}

// sourceFailureCache 保留一次 Generate 内各星的实际失败回执；并行预检只短暂持有元数据锁。
type sourceFailureCache struct {
	mu      sync.Mutex
	planets map[int64][]sourceFailureReceipt
}

// lookup 匹配失败矿种之前的全部速率和布局属性。边界：证据自身负责判定当前矿量能否复用。
func (cache *sourceFailureCache) lookup(id int64, mines []sourceMine) *planet.Error {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	for _, receipt := range cache.planets[id] {
		index := len(receipt.prefix) - 1
		if index >= len(mines) || !slices.Equal(receipt.prefix[:index], mines[:index]) {
			continue
		}
		terminal := mines[index]
		requested := terminal.Rate
		terminal.Rate = 0
		if terminal == receipt.prefix[index] {
			if failure := receipt.failure.Failure(requested); failure != nil {
				return failure
			}
		}
	}
	return nil
}

// remember 只保存实际预检返回的稳定失败区间；边界：避免为相同前缀和设备保留重复合同。
func (cache *sourceFailureCache) remember(id int64, mines []sourceMine, failure *planet.MiningFailureRange) {
	prefix := slices.Clone(mines[:failure.MineIndex()+1])
	prefix[len(prefix)-1].Rate = 0
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.planets == nil {
		cache.planets = make(map[int64][]sourceFailureReceipt)
	}
	for i := range cache.planets[id] {
		if slices.Equal(cache.planets[id][i].prefix, prefix) {
			cache.planets[id][i].failure = failure
			return
		}
	}
	cache.planets[id] = append(cache.planets[id], sourceFailureReceipt{prefix: prefix, failure: failure})
}
