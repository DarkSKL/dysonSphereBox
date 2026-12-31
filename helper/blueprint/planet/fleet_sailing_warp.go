package planet

// 文件职责：为矿产出口中继比较不同航向排序，核实纯短途塔能够释放的补给槽。
// 使用：第一次配船时登记本次新增的槽，重新分派之后、补给入口及进料口施工之前核对。
// 边界：既有翘曲器、带口、交付仓和其他货物均不改写。补给不能安全撤回时放弃该候选。

import (
	"cmp"
	"slices"

	"DysonSphereBox/helper/industryplan"
)

// sailingWarperSlots 只记录由本次配船从全空槽写入的完整参数。下标与施工对象编号必须一致。
type sailingWarperSlots map[int32]struct {
	slot int
	data [6]int32
}

// reserve 沿用原补给槽容量和实装检查，不为既有中继或已经指定用途的槽出具回收凭证。
func (slots sailingWarperSlots) reserve(req *Request, tower, cargo int) error {
	b := &req.Objects[tower].Building
	free := -1
	if slots != nil && b.Index == int32(tower) && len(b.Parameters) == 2048 && stationSlot(b, fleetWarperItem) < 0 {
		free = stationSlot(b, 0)
		if free >= 0 && [6]int32(b.Parameters[6*free:]) != [6]int32{} {
			free = -1
		}
	}
	if err := reserveFleetWarper(req, tower, cargo); err != nil {
		return err
	}
	if free >= 0 && stationSlot(b, fleetWarperItem) == free {
		v := slots[b.Index]
		v.slot, v.data = free, [6]int32(b.Parameters[6*free:])
		slots[b.Index] = v
	}
	return nil
}

// canRelease 先检查整塔其余订单，再检查补给槽、接带、出货及交付凭证。只生成待清清单，不动实物。
func (reserved sailingWarperSlots) canRelease(req *Request, slots []sailingSlot, next []industryplan.FleetCargo) ([]int32, bool) {
	var release []int32
	for i, slot := range slots {
		if slot.cargo.WarperRatePerMinute <= 0 || next[i].WarperRatePerMinute > 0 {
			continue
		}
		needed := false
		for j, other := range slot.station.Cargo {
			if &slot.station.Cargo[j] != slot.cargo && other.WarperRatePerMinute > 0 {
				needed = true
				break
			}
		}
		if needed {
			continue
		}
		index := slot.station.BuildingIndex
		r, ok := reserved[index]
		if !ok || r.slot < 0 || r.slot >= 5 || index < 0 || int(index) >= len(req.Objects) {
			return nil, false
		}
		b := &req.Objects[index].Building
		key := fleetFeed{index, fleetWarperItem}
		if b.Index != index || b.ItemID != 2104 || b.ModelIndex != 50 || len(b.Parameters) != 2048 ||
			r.data[0] != fleetWarperItem || r.data[1] != 2 || r.data[2] != 0 || r.data[3] <= 0 ||
			[6]int32(b.Parameters[6*r.slot:]) != r.data || stationSlot(b, fleetWarperItem) != r.slot ||
			req.directImports[key] != 0 || req.exportFeeds[key] != 0 {
			return nil, false
		}
		// 入带可向同货的任一空仓落料。保守地只释放没有接带的纯中继塔新补给槽。
		for n := range 12 {
			if b.Parameters[192+4*n] != 0 {
				return nil, false
			}
		}
		for _, p := range req.localPorts {
			if p.BuildingIndex == int(index) && p.ItemID == fleetWarperItem {
				return nil, false
			}
		}
		release = append(release, index)
	}
	return release, true
}

// sailingOrders 保留原先按单次扣电排序的候选，另试单位船时功率和曲速分档。
// 同一套塔序使用相同的排序，候选并列时保留先前结果。不改入参的航向顺序。
func sailingOrders(lanes []industryplan.Route) [][]industryplan.Route {
	orders := [][]industryplan.Route{lanes}
	for _, mode := range []int{0, 1, -1} {
		ordered := slices.Clone(lanes)
		slices.SortFunc(ordered, func(a, b industryplan.Route) int {
			if mode != 0 && (a.WarperRatePerMinute > 0) != (b.WarperRatePerMinute > 0) {
				if a.WarperRatePerMinute > 0 {
					return -mode
				}
				return mode
			}
			return cmp.Or(cmp.Compare(b.VesselEnergyMJ/b.RoundTripSeconds, a.VesselEnergyMJ/a.RoundTripSeconds),
				cmp.Compare(b.VesselEnergyMJ, a.VesselEnergyMJ), cmp.Compare(a.ToPlanetID, b.ToPlanetID))
		})
		if !slices.ContainsFunc(orders, func(old []industryplan.Route) bool {
			return slices.EqualFunc(old, ordered, func(a, b industryplan.Route) bool { return a.ToPlanetID == b.ToPlanetID })
		}) {
			orders = append(orders, ordered)
		}
	}
	return orders
}
