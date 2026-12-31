package planet

// 文件职责：补给实装后，缩短独立发船中继到供货塔的最远一程。
// 使用：专用中继仍因供方共用机位超限时，从同一份配船和补给合同局部移塔。
// 边界：不动已接带或共用其它货槽的塔，不改变任何派船量和供需角色，不代替整星供电及成图复核。

import (
	"context"
	"math"
	"slices"

	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/industryplan/search"
)

// shiftWarpRelays 只处理补给前可发货、补给后超限的供方。所有新址仍须通过原机位与充电计算。
func shiftWarpRelays(ctx context.Context, req *Request, input ProductionRequest, catalog *placement.Catalog, actual *industryplan.PlanetActual, blocked dispatchConflict) bool {
	if catalog == nil || len(input.Options.dedicatedRelays) == 0 || input.Plan.MaterialQuote() || actual.WarperFeed == nil || ctx.Err() != nil {
		return false
	}
	item, _, _ := blockedLocalCargo(blocked.slots, blocked.fleet)
	if item == fleetWarperItem || !slices.Contains(input.Options.dedicatedRelays, item) {
		return false
	}
	group, warp := blocked.slots[item], blocked.slots[fleetWarperItem]
	if group == nil || warp == nil || !warp.active {
		return false
	}
	overloaded := map[int]bool{}
	for _, d := range warp.sinks {
		if d.load > 0 && blocked.fleet[d.tower] > 99 && blocked.fleet[d.tower]-d.load <= 99 {
			overloaded[d.tower] = true
		}
	}
	if !slices.ContainsFunc(group.sources, func(s localDroneEndpoint) bool { return s.load > 0 && overloaded[s.tower] }) {
		return false
	}
	// 对同一批货只取最远一程。其余货种（含船用补给）沿用实测占机，排序不使用舍入容差。
	cargo, speed := float64(input.Options.DroneCargo), input.Options.DroneSpeed
	fits := func(p Position) bool {
		for _, s := range group.sources {
			if s.rate <= 0 {
				continue
			}
			arc := ilsDroneArc(req.Objects[s.tower].First, p)
			load := blocked.fleet[s.tower] - s.load + min(group.rate, s.rate)/cargo*droneTripMinutes(arc, speed)
			if math.Ceil(load)+1 > 100 {
				return false
			}
		}
		return true
	}
	var move []int
	for _, d := range group.sinks {
		if d.rate > 0 && !fits(req.Objects[d.tower].First) && freeWarpRelay(req, actual, d.tower, item) {
			move = append(move, d.tower)
		}
	}
	if len(move) == 0 {
		return false
	}
	slices.Sort(move)
	move = slices.Compact(move)
	// 仅去掉待移的独立塔本身。其它同图塔、存档建筑、矿体及地表限制仍按正常补塔流程检查。
	occupied := newObstacleIndex(req.Obstacles)
	for _, mineral := range req.minerals {
		occupied.add(mineral)
	}
	chunk, start := *req, 0
	chunk.Obstacles = nil
	for _, stop := range append(slices.Clone(move), len(req.Objects)) {
		if search.Checkpoint(ctx) != nil {
			return false
		}
		chunk.Objects = req.Objects[start:stop]
		for _, o := range extendOccupancy(chunk, catalog) {
			occupied.add(o)
		}
		start = stop + 1
	}
	before := make(map[int]Position, len(move))
	after := make(map[int]Position, len(move))
	for _, i := range move {
		o := req.Objects[i]
		radius := groundRadius(catalog, o.Building)
		p, ok := nearWarpRelay(ctx, o.First, func(p Position) bool {
			if !fits(p) {
				return false
			}
			center, err := world(p)
			if err != nil || occupied.conflicts(center, radius) || occupied.stationConflict(center, 2104) {
				return false
			}
			o.First, o.Second = p, p
			return !req.terrainConflict([]Object{o}, catalog)
		})
		if !ok {
			return false
		}
		occupied.add(Obstacle{Position: p, Radius: radius, stationItem: 2104, plannedStation: true})
		before[i], after[i] = req.Objects[i].First, p
	}
	if search.Checkpoint(ctx) != nil {
		return false
	}
	// 首次失败已经关闭了参与核算各塔的自动补机。货量和供需槽未变，重算只在成功时设置配机量及充电表。
	receipt := *actual
	receipt.Fleet = slices.Clone(actual.Fleet)
	receipt.Warnings = slices.Clone(actual.Warnings)
	for j := range receipt.Fleet {
		station := &receipt.Fleet[j]
		if p, ok := after[int(station.BuildingIndex)]; ok {
			station.Longitude = math.Remainder(p.Longitude, 2*math.Pi) * 180 / math.Pi
			station.Latitude = p.Latitude * 180 / math.Pi
		}
	}
	for i, p := range after {
		req.Objects[i].First, req.Objects[i].Second = p, p
	}
	previous := req.dronePowerMW
	if accountLocalFreight(req, input, &receipt) != nil {
		for i, p := range before {
			req.Objects[i].First, req.Objects[i].Second = p, p
		}
		req.dronePowerMW = previous
		return false
	}
	*actual = receipt
	return true
}

// freeWarpRelay 仅接受本轮船队新建的单货中继，检查带口、正反连接、进口和实物带路证明。
func freeWarpRelay(req *Request, actual *industryplan.PlanetActual, tower, item int) bool {
	o := &req.Objects[tower]
	b := &o.Building
	if actual.WarperFeed == nil || o.Module != "船队转运" || o.First != o.Second || o.First.Height != 0 || b.Index != int32(tower) ||
		b.ItemID != 2104 || b.ModelIndex != 50 || len(b.Parameters) != 2048 || b.InputObjIdx != -1 || b.OutputObjIdx != -1 ||
		!isLocalRelay(b, item) || stationSlot(b, fleetWarperItem) < 0 || int32(tower) == actual.WarperFeed.BuildingIndex {
		return false
	}
	for n := range 12 {
		if b.Parameters[192+4*n] != 0 {
			return false
		}
	}
	for n := range 5 {
		p := b.Parameters[6*n:]
		if p[0] != 0 && int(p[0]) != item && !(p[0] == fleetWarperItem && p[1] == 2 && p[2] == 0) {
			return false
		}
	}
	if !slices.ContainsFunc(actual.Fleet, func(s industryplan.FleetStation) bool {
		return s.BuildingIndex == b.Index && len(s.Cargo) == 1 && s.Cargo[0].ItemID == item && s.Cargo[0].WarperRatePerMinute > 0
	}) {
		return false
	}
	for _, p := range req.localPorts {
		if p.BuildingIndex == tower && (p.Kind != warperDemand || p.ItemID != fleetWarperItem) {
			return false
		}
	}
	for _, in := range actual.InboundSinks {
		if in.BuildingIndex == b.Index {
			return false
		}
	}
	for feed := range req.exportFeeds {
		if feed.building == b.Index {
			return false
		}
	}
	for feed := range req.directImports {
		if feed.building == b.Index {
			return false
		}
	}
	for _, m := range req.mineCoverage {
		if m.BuildingIndex+1 == tower {
			return false
		}
	}
	for i := range req.Objects {
		ref := &req.Objects[i].Building
		if ref.InputObjIdx == b.Index || ref.OutputObjIdx == b.Index {
			return false
		}
	}
	return true
}

// nearWarpRelay 按同心方环补查旧址附近的真实粘贴格，每一纬线重新计算经格，跨接缝仍按同一坐标系吸附。
func nearWarpRelay(ctx context.Context, origin Position, valid func(Position) bool) (Position, bool) {
	_, center, _ := snapWirePoint(powerGridPoint(origin))
	for ring := 1; ring <= 16; ring++ {
		if search.Checkpoint(ctx) != nil {
			return Position{}, false
		}
		for row := max(-wireLastRow, center-ring); row <= min(wireLastRow, center+ring); row++ {
			lat := float64(float32(row) * float32(wireLatitudeStep))
			step := wireRows[row+wireLastRow].step
			col := math.Round(origin.Longitude / step)
			width := math.Round(2 * math.Pi / step)
			for x := -ring; x <= ring; x++ {
				if x != -ring && x != ring && row != center-ring && row != center+ring {
					continue
				}
				p := Position{Latitude: lat, Longitude: math.Mod(col+float64(x)+width, width) * step}
				if valid(p) {
					return p, true
				}
			}
		}
	}
	return Position{}, false
}
