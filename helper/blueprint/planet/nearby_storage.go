package planet

// 文件职责：只为本次追加的本地余料仓选择更短的配送航程。
// 使用：原补仓流程已全部成功，配船和整星电网尚未生成。边界：保留原仓位备选，坐标变化仍须通过完整实装核验。

import (
	"context"
	"math"

	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
)

// preferNearbyStorage 职责：整批比较同货补仓塔的实接配送距离。使用：仅在选址重试时调用。
// 边界：进口、供电、外供及混合用途保留原位置。没有完整供货带口或新位置不足时不动任何一座同货塔。
func preferNearbyStorage(ctx context.Context, req *Request, input ProductionRequest, actual *industryplan.PlanetActual, catalog *placement.Catalog, first int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !input.Options.NearbyFreight || first < 0 || first >= len(req.Objects) {
		return nil
	}
	groups := localFreightSlots(req, input.Plan, actual, input.Options.DroneCargo)
	// 供端必须有实接的制造出带或采集带，不使用合同总量推断单个塔的发货量。
	feeds := make(map[fleetFeed]float64)
	for _, p := range req.localPorts {
		if p.Kind != "external-input" && p.Kind != warperFeed && p.Kind != warperDemand {
			feeds[fleetFeed{int32(p.BuildingIndex), p.ItemID}] += p.RatePerMinute
		}
	}
	for _, m := range req.mineCoverage {
		feeds[fleetFeed{int32(m.BuildingIndex + 1), m.ItemID}] += m.RatePerMinute
	}
	mixed := make(map[int]bool)
	for _, p := range input.Plan.Ports {
		if p.Kind != "storage" && p.Kind != "mining" && p.RatePerMinute > 0 {
			mixed[p.ItemID] = true
		}
	}
	var prefix []Obstacle
	for i := first; i < len(req.Objects); {
		if err := ctx.Err(); err != nil {
			return err
		}
		item := req.Objects[i].Item
		start := i
		for i < len(req.Objects) && req.Objects[i].Item == item {
			i++
		}
		g := groups[item]
		if mixed[item] || g == nil || g.unknown || len(g.sinks) != i-start || len(g.sources) == 0 ||
			!storageSupplyKnown(req, g, item, start, first, feeds) {
			continue
		}
		rate := g.transferRate()
		if !(rate > 0) || math.IsInf(rate, 0) {
			continue
		}
		// 复用中继候选的球面格网和带量权重。只在本批内累计障碍，不改动既有塔和稍后其它货物的预留位置。
		search := fleetDispatch{
			req: req, rates: map[int]float64{item: rate},
			droneCargo: float64(input.Options.DroneCargo), droneSpeed: input.Options.DroneSpeed,
			relaySources: map[int][]localDroneEndpoint{item: g.sources},
		}
		sites := search.rankedRelaySites(ctx, item)
		if len(sites) < i-start || ctx.Err() != nil {
			continue
		}
		if prefix == nil {
			base := *req
			base.Objects = req.Objects[:first]
			prefix = append(extendOccupancy(base, catalog), req.minerals...)
		}
		index := newObstacleIndex(prefix)
		radius := groundRadius(catalog, req.Objects[start].Building)
		reserve := func(p Position) {
			index.add(Obstacle{Position: p, Radius: radius, stationItem: 2104, plannedStation: true})
		}
		for j := first; j < len(req.Objects); j++ {
			if j < start || j >= i {
				reserve(req.Objects[j].First)
			}
		}
		positions := make([]Position, 0, i-start)
		tower := req.Objects[start]
		for _, site := range sites {
			if err := ctx.Err(); err != nil {
				return err
			}
			p := site.position
			center, err := world(p)
			tower.First, tower.Second = p, p
			if err != nil || index.conflicts(center, radius) || index.stationConflict(center, 2104) ||
				req.terrainConflict([]Object{tower}, catalog) {
				continue
			}
			positions = append(positions, p)
			reserve(p)
			if len(positions) == i-start {
				break
			}
		}
		if len(positions) == i-start && ctx.Err() == nil && storageShorter(req, g.sources, start, positions, rate) {
			for j, p := range positions {
				t := &req.Objects[start+j]
				t.First, t.Second = p, p
			}
		}
	}
	return ctx.Err()
}

// storageSupplyKnown 检查供货塔、独立余料仓和供货速率能否逐一定位。只接受现有本供与新增本需。
func storageSupplyKnown(req *Request, group *localCargoSlots, item, start, first int, feeds map[fleetFeed]float64) bool {
	for _, s := range group.sources {
		rate := feeds[fleetFeed{int32(s.tower), item}]
		if s.tower < 0 || s.tower >= first || !(rate > 0) || math.IsInf(rate, 0) || rate != s.rate {
			return false
		}
		b := &req.Objects[s.tower].Building
		slot := stationSlot(b, item)
		if slot < 0 || b.Parameters[6*slot+2] != 0 {
			return false
		}
	}
	for i, s := range group.sinks {
		if s.tower != start+i {
			return false
		}
		p := req.Objects[s.tower].Building.Parameters
		if int(p[0]) != item || p[1] != 2 || p[2] != 0 {
			return false
		}
	}
	return true
}

// storageShorter 用每个供端的最大单程弧长比较整批仓位，不假设游戏必定挑最近的仓。
func storageShorter(req *Request, sources []localDroneEndpoint, start int, positions []Position, rate float64) bool {
	var oldCost, newCost float64
	for _, s := range sources {
		from := req.Objects[s.tower].First
		var oldArc, newArc float64
		for i, p := range positions {
			oldArc = max(oldArc, ilsDroneArc(from, req.Objects[start+i].First))
			newArc = max(newArc, ilsDroneArc(from, p))
		}
		weight := min(rate, s.rate)
		oldCost += oldArc * weight
		newCost += newArc * weight
	}
	return newCost < oldCost
}
