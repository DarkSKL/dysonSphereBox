package industryplan

// 文件职责：核算星际进口的在途订单与实物接货能力。使用：分工报价、收货补塔和换线复核。
// 边界：运力、供电与本地派机分别核验，不将玩家外供、返航时间或普通本地仓计为星际收货。

import (
	"fmt"
	"math"

	"DysonSphereBox/helper/transport"
)

// InboundCargo 职责：记录一星一种进口的预订合同。使用：每条同源航线先取整船再汇总。边界：不分摊给其它货物。
type InboundCargo struct {
	ItemID        int     // 远需货物。
	Batches       int     // 全部去程同时占用的整船批次。
	Cargo         float64 // 归一化后的单船件数。
	RatePerMinute float64 // 同一收货地此物品的合计速率。
}

// InboundSink 职责：保存远需槽的实际带路或中转机位上限。使用：换线和分图后逐塔配对。边界：独立交付无需本地转发。
type InboundSink struct {
	Direct              bool    // 混合用途里独立交付或分仓的专用份额。不能被增加的生产中继挤占。
	Reserve             int     // 正整数标记实测分流后的额外接收槽及装入次序。普通远需槽为零。
	Relay               bool    // 新增本供远需槽按逐塔分流上限核算本地派机，重签不得增加该槽负荷。
	BuildingIndex       int32   // 整星建筑编号。
	Longitude, Latitude float64 // 与配船表一致，单位为度。
	ItemID              int     // 本槽货物。
	RatePerMinute       float64 // 实际出带消耗速率或已核算的进口转发上限。
	Batches             int     // 本槽可容纳的完整船次。
}

// inboundContracts 职责：按收货星聚合同源货单。使用：每次完成燃料、换线和撤并后重新报价。
// 边界：只计启用船队的航线。逻辑流：1. 合并相同起讫与货物 => 2. 各线按去程取整 => 3. 按收端合计。
func inboundContracts(routes []Route, cargo float64) (map[int64]map[int]InboundCargo, error) {
	type lane struct {
		from, to int64
		item     int
	}
	positions := make(map[lane]int, len(routes))
	merged := make([]Route, 0, len(routes))
	for _, route := range routes {
		if route.VesselLoad <= 0 {
			continue
		}
		key := lane{route.FromPlanetID, route.ToPlanetID, route.ItemID}
		if i, ok := positions[key]; ok {
			if merged[i].OutboundSeconds != route.OutboundSeconds {
				return nil, fmt.Errorf("星球 %d 物品 %d 的相同航线去程时间不一致", key.to, key.item)
			}
			merged[i].RatePerMinute += route.RatePerMinute
		} else {
			positions[key] = len(merged)
			merged = append(merged, route)
		}
	}
	result := make(map[int64]map[int]InboundCargo)
	for _, route := range merged {
		id, item := route.ToPlanetID, route.ItemID
		n, err := transport.InboundBatches(route.RatePerMinute, route.OutboundSeconds, cargo)
		if err != nil {
			return nil, fmt.Errorf("星球 %d 进口物品 %d：%w", id, item, err)
		}
		if result[id] == nil {
			result[id] = make(map[int]InboundCargo)
		}
		entry := result[id][item]
		if n > math.MaxInt-entry.Batches {
			return nil, fmt.Errorf("星球 %d 物品 %d 的整船预订量超出计算范围", id, item)
		}
		entry.ItemID, entry.Cargo = item, cargo
		entry.Batches += n
		entry.RatePerMinute += route.RatePerMinute
		result[id][item] = entry
	}
	return result, nil
}

// MissingBatches 职责：按总整船预订和每座带路或中转塔的消纳速率，计算需额外分流的船次。
// 使用：落位与复验共用。边界：已计入实物的直接槽只扣不能消纳的部分，空闲出带不增加物理容量。
func (c InboundCargo) MissingBatches(actual PlanetActual) int {
	// 先按整数比较，极大值也不能因浮点舍入而把缺槽误判为通过。
	physical := actual.InboundCapacity[c.ItemID]
	if physical <= 0 {
		return c.Batches
	}
	missing := float64(c.Batches - physical)
	for _, sink := range actual.InboundSinks {
		if sink.ItemID == c.ItemID {
			missing += max(0, float64(sink.Batches)-sink.RatePerMinute/c.RatePerMinute*float64(c.Batches))
		}
	}
	return max(0, c.Batches-physical, int(math.Ceil(missing-1e-9)))
}

// checkInbound 职责：确认新货单在原图的逐槽容量和带路消纳范围内。使用：交付与重签。边界：有预订却没有物证时拒绝复用。
func checkInbound(site PlanetPlan, actual PlanetActual) error {
	for _, entry := range site.Inbound {
		if entry.Batches <= 0 || entry.Cargo <= 0 || !finite(entry.Cargo) || entry.RatePerMinute <= 0 || !finite(entry.RatePerMinute) {
			return fmt.Errorf("星球 %d 物品 %d 的在途收货合同无效", site.PlanetID, entry.ItemID)
		}
		if missing := entry.MissingBatches(actual); missing > 0 {
			return fmt.Errorf("星球 %d 物品 %d 需要预留 %d 个整船批次，按实际远需槽与带路、中转上限还差 %d 船", site.PlanetID, entry.ItemID, entry.Batches, missing)
		}
	}
	return nil
}

// sameInboundCargo 职责：区分换线和装载规格变化。使用：重签逐星回执前。边界：预订船次可增减，单船载量与货物流量必须保持。
func sameInboundCargo(before, after []InboundCargo) bool {
	if len(before) != len(after) {
		return false
	}
	for i, entry := range before {
		next := after[i]
		if entry.ItemID != next.ItemID || entry.Cargo != next.Cargo || !sameExchangeRate(entry.RatePerMinute, next.RatePerMinute) {
			return false
		}
	}
	return true
}
