package planet

// 文件职责：将按轨道距离报价的航向约束落实到实际发货塔。
// 使用：实物派船前拆分曲速阈值没有交集的同货远近航线，派船后恢复逐目的星船单。
// 边界：不改变原合同总物料、翘曲器、仓位、每塔船数或原始用户参数。

import (
	"fmt"
	"math"

	"DysonSphereBox/helper/industryplan"
)

// warpGroup 是同货、同派遣类别或同塔可兼容的一组合同。仅当共用阈值不可行时才给同货分组。
type warpGroup struct {
	low, high float64 // 非曲速严格下界和曲速闭上界，单位为派遣米。
	rate      float64
	split     bool
	legs      []industryplan.Route
}

func (g *warpGroup) include(r industryplan.Route) {
	if r.WarperRatePerMinute > 0 {
		if g.high == 0 || g.high > r.OrbitMinMeters {
			g.high = r.OrbitMinMeters
		}
	} else {
		g.low = max(g.low, r.OrbitMaxMeters)
	}
	g.rate += r.RatePerMinute
	g.legs = append(g.legs, r)
}

// permits 判断两个航向集合是否存在同一可写的整数门槛。两侧各取实际订单的最紧约束。
func (g warpGroup) permits(other warpGroup) bool {
	low := max(20000, math.Floor(max(g.low, other.low))+1)
	high := float64(math.MaxInt32)
	for _, hi := range []float64{g.high, other.high} {
		if hi > 0 {
			high = min(high, math.Floor(hi))
		}
	}
	return low <= high
}

func (g warpGroup) pricing(item int) industryplan.FleetCargo {
	c := industryplan.FleetCargo{ItemID: item}
	for _, r := range g.legs {
		c.WarperRatePerMinute += r.WarperRatePerMinute
		c.VesselLoad += r.VesselLoad
		c.TripsPerShipSecond += r.VesselLoad / r.RoundTripSeconds
		c.MaxVesselMW = max(c.MaxVesselMW, r.VesselEnergyMJ/r.RoundTripSeconds)
		c.MaxTripEnergyMJ = max(c.MaxTripEnergyMJ, r.VesselEnergyMJ)
	}
	if c.VesselLoad > 0 {
		c.TripsPerShipSecond /= c.VesselLoad
	}
	return c
}

// orbitGroups 按整星合同顺序建立派船分组。每个同货目的星只会落在其中一组。
func (a *fleetDispatch) orbitGroups(plan industryplan.PlanetPlan) error {
	if len(plan.OrbitRoutes) == 0 {
		return nil
	}
	groups := make(map[int]warpGroup, len(plan.OutboundFleet))
	for _, r := range plan.OrbitRoutes {
		if r.FromPlanetID != plan.PlanetID || r.ToPlanetID <= 0 || r.FromPlanetID == r.ToPlanetID ||
			!(r.OrbitMaxMeters >= r.OrbitMinMeters && r.OrbitMinMeters > 0 && r.VesselLoad > 0 && r.RoundTripSeconds > 0 && r.RatePerMinute > 0 && r.VesselEnergyMJ > 0 && r.WarperRatePerMinute >= 0) {
			return fmt.Errorf("星球 %d 缺少有效的轨道航程与货量", plan.PlanetID)
		}
		g := groups[r.ItemID]
		g.include(r)
		groups[r.ItemID] = g
	}
	var cargo []industryplan.FleetCargo
	for _, c := range a.cargo {
		g := groups[c.ItemID]
		sum := g.pricing(c.ItemID)
		if len(g.legs) == 0 || !sailingEqual(sum.VesselLoad, c.VesselLoad) || !sailingEqual(sum.WarperRatePerMinute, c.WarperRatePerMinute) {
			return fmt.Errorf("星球 %d 物品 %d 的原始船时或翘曲器合同与轨道报价不符", plan.PlanetID, c.ItemID)
		}
		delete(groups, c.ItemID)
		if g.permits(g) {
			cargo = append(cargo, c)
			a.groups = append(a.groups, g)
			continue
		}
		if !plan.ManualRoutes {
			return fmt.Errorf("星球 %d 物品 %d 的远近航线需要逐塔配对", plan.PlanetID, c.ItemID)
		}
		near, far := warpGroup{split: true}, warpGroup{split: true}
		for _, r := range g.legs {
			if r.WarperRatePerMinute > 0 {
				far.include(r)
			} else {
				near.include(r)
			}
		}
		if len(near.legs) == 0 || len(far.legs) == 0 || !near.permits(near) || !far.permits(far) {
			return fmt.Errorf("星球 %d 物品 %d 拆分后仍无可用派遣门槛", plan.PlanetID, c.ItemID)
		}
		// 直连口优先承接每分钟可运量较大的分组，减少直供带路空余的周转。
		first, second := near, far
		if far.rate*near.pricing(c.ItemID).VesselLoad > near.rate*far.pricing(c.ItemID).VesselLoad {
			first, second = far, near
		}
		for _, group := range []warpGroup{first, second} {
			cargo = append(cargo, group.pricing(c.ItemID))
			a.groups = append(a.groups, group)
		}
	}
	if len(groups) != 0 {
		return fmt.Errorf("星球 %d 的航程清单有未签货物", plan.PlanetID)
	}
	a.cargo = cargo
	return nil
}

// compatibleGroup 用每个已装货的分组共同约束这一座塔，空塔和旧版无轨道的输入保留原规则。
func (a *fleetDispatch) compatibleGroup(h *fleetHold, i int) bool {
	if len(a.groups) == 0 {
		return true
	}
	for j, used := range h.load {
		if used > 0 && i != j && (a.cargo[i].ItemID == a.cargo[j].ItemID || !a.groups[i].permits(a.groups[j])) {
			return false
		}
	}
	return true
}

// signOrbitOrders 记录拆开的实际份额。同一目的星的多条同货清单使用相同的实配比例。
func signOrbitOrders(plan industryplan.PlanetPlan, fleet []industryplan.FleetStation, orders map[int32]map[int]map[int64]float64) (map[int32]map[int]map[int64]float64, error) {
	if len(plan.OrbitRoutes) == 0 {
		return orders, nil
	}
	a := fleetDispatch{cargo: plan.OutboundFleet}
	if err := a.orbitGroups(plan); err != nil {
		return nil, err
	}
	for i, g := range a.groups {
		if !g.split {
			continue
		}
		base := a.cargo[i]
		if orders == nil {
			orders = map[int32]map[int]map[int64]float64{}
		}
		total := 0.
		for _, s := range fleet {
			for _, c := range s.Cargo {
				if c.ItemID != base.ItemID || (c.WarperRatePerMinute > 0) != (base.WarperRatePerMinute > 0) {
					continue
				}
				f := c.VesselLoad / base.VesselLoad
				if !(f > 0 && f <= 1+fleetEpsilon) || len(orders[s.BuildingIndex][c.ItemID]) != 0 {
					return nil, fmt.Errorf("塔 %d 发往不同曲速区间的货槽份额重复或无效", s.BuildingIndex)
				}
				total += f
				if orders[s.BuildingIndex] == nil {
					orders[s.BuildingIndex] = map[int]map[int64]float64{}
				}
				part := map[int64]float64{}
				for _, r := range g.legs {
					part[r.ToPlanetID] = f
				}
				orders[s.BuildingIndex][c.ItemID] = part
			}
		}
		if !sailingEqual(total, 1) {
			return nil, fmt.Errorf("物品 %d 的分区船时未配足", base.ItemID)
		}
	}
	return orders, nil
}

// applyOrbitSettings 以最终实配而非整个货种确定每座塔的派遣门槛。
// 在从预览到发布的过渡阶段允许仍有收货槽，供后续拆塔。实际导出必须完成收发隔离。
func applyOrbitSettings(req *Request, plan industryplan.PlanetPlan, actual industryplan.PlanetActual) error {
	if len(plan.OrbitRoutes) == 0 {
		return nil
	}
	byItem := map[int][]industryplan.Route{}
	for _, r := range plan.OrbitRoutes {
		byItem[r.ItemID] = append(byItem[r.ItemID], r)
	}
	for _, s := range actual.Fleet {
		var legs []FleetWarpLeg
		for _, c := range s.Cargo {
			shares := actual.SailingShares[s.BuildingIndex][c.ItemID]
			before := len(legs)
			for _, r := range byItem[c.ItemID] {
				if len(shares) > 0 && !(shares[r.ToPlanetID] > 0) {
					continue
				}
				legs = append(legs, FleetWarpLeg{r.OrbitMinMeters, r.OrbitMaxMeters, r.WarperRatePerMinute > 0})
			}
			if before == len(legs) {
				return fmt.Errorf("发货塔 %d 物品 %d 缺少实配航向", s.BuildingIndex, c.ItemID)
			}
		}
		if s.BuildingIndex < 0 || int(s.BuildingIndex) >= len(req.Objects) || !assignOrbitThreshold(&req.Objects[s.BuildingIndex].Building, plan, legs, true) {
			return fmt.Errorf("发货塔 %d 实际航向未能同时满足轨道距离、补给或射程", s.BuildingIndex)
		}
	}
	return nil
}
