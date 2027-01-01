package planet

// 文件职责：把逐航线的翘曲器消耗落实到逐塔补给与本地配送。使用：派船、收货和电网核验之间。
// 边界：只分摊原有本星补给量，接入带和启动库存须由玩家准备，不更改任何货物合同。

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/transport"
)

// 以下标识仅供原版船用库存与本地运力核算使用，不作为对外物料端口。
const (
	// fleetWarperItem 是原版星际塔自动补充曲速仓的唯一物品，常规货运仍按正常物品处理。
	fleetWarperItem = 1210
	// warperFeed 标记玩家接入的本供槽，使用同星原有用量，不计作制造产出。
	warperFeed = "warper-feed"
	// warperDemand 标记实配船塔的本需槽，仅供机位和用电核算，不计作制造投入。
	warperDemand = "warper-demand"
)

// configureFleetWarp 职责：匹配规划曲速开关和距离。使用：蓝图编码前。边界：原版 -1 取消必备，同时抬高阈值以免已有库存触发曲速。
func configureFleetWarp(b *blueprint.Building, plan industryplan.PlanetPlan) {
	if b.ItemID != 2104 || len(b.Parameters) <= 325 {
		return
	}
	if plan.WarpDisabled {
		b.Parameters[324], b.Parameters[325] = math.MaxInt32, -1
	} else if plan.WarpDistance > 0 {
		b.Parameters[324], b.Parameters[325] = int32(math.Round(plan.WarpDistance)), 1
	}
}

// fitsFleetWarper 职责：对增广路径预留补给槽。使用：每次加入货物前。边界：已有本供、远需和仓储不改写，装运翘曲器本身时可共用本需中继。
func fitsFleetWarper(b *blueprint.Building, item, slot int) bool {
	if len(b.Parameters) != 2048 || b.ModelIndex != 50 {
		return false
	}
	spare := 0
	for n := range 5 {
		p := b.Parameters[n*6:]
		switch p[0] {
		case fleetWarperItem:
			return p[1] == 2 && p[2] == 1 && p[3] > 0
		case 0:
			spare++
		}
	}
	return spare > 1 || spare == 1 && (slot >= 0 || item == fleetWarperItem)
}

// reserveFleetWarper 职责：为最终配船的远航塔写入本地需求。使用：分配船时后。边界：保留已存在的同货中继，至少容纳两批无人机货物。
func reserveFleetWarper(req *Request, tower, cargo int) error {
	b := &req.Objects[tower].Building
	if isLocalRelay(b, fleetWarperItem) {
		return nil
	}
	slot := stationSlot(b, 0)
	capacity, err := transport.StationItemCapacity(2104)
	if err != nil {
		return err
	}
	if slot < 0 || stationSlot(b, fleetWarperItem) >= 0 || cargo > capacity/2 {
		return &Error{PlanetID: req.PlanetID, Item: fleetWarperItem, Code: "PLANET_FLEET_ROUTE", Message: fmt.Sprintf("%d 号塔没有可用的翘曲器补给槽", tower)}
	}
	p := b.Parameters[slot*6:]
	p[0], p[1], p[2], p[3] = fleetWarperItem, 2, 0, int32(max(100, (2*cargo+99)/100*100))
	return nil
}

// closeUnassignedExports 职责：关闭未配船的同货远供，防止挤占已核定的船时。使用：补齐合同塔数后。边界：库存、本地供需和非出口货物不变。
func closeUnassignedExports(req *Request, plan industryplan.PlanetPlan, fleet []industryplan.FleetStation) {
	exports := map[int]bool{}
	for _, c := range plan.OutboundFleet {
		exports[c.ItemID] = true
	}
	assigned := map[fleetFeed]bool{}
	for _, s := range fleet {
		for _, c := range s.Cargo {
			assigned[fleetFeed{s.BuildingIndex, c.ItemID}] = true
		}
	}
	for i := range req.Objects {
		b := &req.Objects[i].Building
		if b.ItemID != 2104 || len(b.Parameters) < 30 {
			continue
		}
		for n := range 5 {
			p := b.Parameters[n*6:]
			if p[2] == 1 && exports[int(p[0])] && !assigned[fleetFeed{int32(i), int(p[0])}] {
				p[2] = 0
			}
		}
	}
}

// supplyFleetWarpers 职责：设置唯一的本星船用接入点并登记每个收货端的实际流量。使用：实配船塔和进口塔固定后。
// 边界：本地流不加入 actual.Ports，不会产生第二笔翘曲器外供。新增塔仍须通过间距、供电、机位和总塔数核验。
// 逻辑流：1. 核对按船时分摊后的总量 => 2. 找未配船的空槽或新建塔 => 3. 登记本地流，交给无人机预算统一核算。
func supplyFleetWarpers(ctx context.Context, req *Request, input ProductionRequest, catalog *placement.Catalog, fleet []industryplan.FleetStation, actual ...*industryplan.PlanetActual) error {
	var contracted, total float64
	for _, c := range input.Plan.OutboundFleet {
		contracted += c.WarperRatePerMinute
	}
	if contracted == 0 {
		return nil
	}
	assigned := map[int]bool{}
	var sinks []localDroneEndpoint
	for _, station := range fleet {
		i := int(station.BuildingIndex)
		assigned[i] = true
		var rate float64
		for _, c := range station.Cargo {
			rate += c.WarperRatePerMinute
		}
		if rate > 0 {
			sinks = append(sinks, localDroneEndpoint{tower: i, rate: rate})
			total += rate
		}
	}
	if len(sinks) == 0 || math.Abs(total-contracted) > fleetEpsilon*max(1, contracted) {
		return &Error{PlanetID: req.PlanetID, Item: fleetWarperItem, Code: "PLANET_FLEET_ROUTE", Message: "实物配船塔的翘曲器补给量与本星航线不一致"}
	}
	belt, err := transport.BeltCapacityPerMinute(max(1, input.Options.Setting.BeltLv))
	if err != nil {
		return err
	}
	ports := int(math.Ceil(contracted / belt))
	if ports > 12 {
		return &Error{PlanetID: req.PlanetID, Item: fleetWarperItem, Code: "PLANET_FLEET_ROUTE", Message: "翘曲器补给超出单座星际塔全部带口的输入能力"}
	}
	index := existingWarperFeed(req, assigned, sinks, ports)
	if index < 0 {
		pos, ok := req.stationGridSite(ctx, append(extendOccupancy(*req, catalog), req.minerals...), catalog, true)
		if !ok {
			if err := ctx.Err(); err != nil {
				return err
			}
			return &Error{PlanetID: req.PlanetID, Item: fleetWarperItem, Code: "PLANET_FLEET_SITE", Message: "翘曲器本供缺少可接入的空槽，且找不到满足间距的新塔落点"}
		}
		tower := stationObject(nextObjectIndex(req.Objects), pos, fleetWarperItem, 1, 0, false)
		tower.Module = "翘曲器补给"
		index = len(req.Objects)
		req.Objects = append(req.Objects, tower)
	} else {
		b := &req.Objects[index].Building
		p := b.Parameters[stationSlot(b, 0)*6:]
		capacity, err := transport.StationItemCapacity(2104)
		if err != nil {
			return err
		}
		p[0], p[1], p[2], p[3] = fleetWarperItem, 1, 0, int32(capacity)
	}
	req.localPorts = append(req.localPorts, build.BoundaryPort{Kind: warperFeed, ItemID: fleetWarperItem, BuildingIndex: index, RatePerMinute: total})
	for _, sink := range sinks {
		req.localPorts = append(req.localPorts, build.BoundaryPort{Kind: warperDemand, ItemID: fleetWarperItem, BuildingIndex: sink.tower, RatePerMinute: sink.rate})
	}
	feed, notice := warperFeedNotice(req, index)
	for _, a := range actual {
		a.WarperFeed = &feed
		a.Warnings = append(a.Warnings, notice)
	}
	return nil
}

// warperFeedNotice 保证换塔后的内部回执和给玩家的接带位置使用同一实物坐标。
func warperFeedNotice(req *Request, index int) (industryplan.FleetStation, string) {
	pos := req.Objects[index].First
	feed := industryplan.FleetStation{BuildingIndex: int32(index), Longitude: math.Remainder(pos.Longitude, 2*math.Pi) * 180 / math.Pi, Latitude: pos.Latitude * 180 / math.Pi}
	return feed, fmt.Sprintf("按最终施工清单中的本星船用翘曲器总量，用足够带速接入 %d 号塔（经度 %.2f°、纬度 %.2f°）的本地供给槽。清单用量为零时无需接入。本地配送按预留上限配机，先备货并等远航塔收到翘曲器后再启航。", index, feed.Longitude, feed.Latitude)
}

// existingWarperFeed 职责：选择满足带口数量的未派船塔。使用：同星只选一次。边界：先缩短按补给量加权的总航程，同距再比较空闲带口。
func existingWarperFeed(req *Request, assigned map[int]bool, sinks []localDroneEndpoint, ports int) int {
	return selectWarperFeed(req, assigned, sinks, ports, nil)
}

// selectWarperFeed 在统一的实物槽位条件下选择接带塔。仅补给共塔退件后才附加派机约束。
func selectWarperFeed(req *Request, assigned map[int]bool, sinks []localDroneEndpoint, ports int, fits func(int, Position) bool) int {
	best, bestFree, cost := -1, 0, math.Inf(1)
	for i := range req.Objects {
		o := &req.Objects[i]
		b := &o.Building
		if b.ItemID != 2104 || assigned[i] || o.Module == isolatedInboundModule || b.ModelIndex != 50 || len(b.Parameters) != 2048 || o.First.Height != 0 ||
			stationSlot(b, fleetWarperItem) >= 0 || stationSlot(b, 0) < 0 {
			continue
		}
		free := 0
		for n := range 12 {
			if b.Parameters[192+n*4] == 0 {
				free++
			}
		}
		if free < ports {
			continue
		}
		var distance float64
		for _, sink := range sinks {
			distance += sink.rate * ilsDroneArc(o.First, req.Objects[sink.tower].First)
		}
		if (distance < cost || distance == cost && free > bestFree) && (fits == nil || fits(i, o.First)) {
			best, bestFree, cost = i, free, distance
		}
	}
	return best
}

// accountFleetWithWarperRetry 职责：补给共用塔使混合派机失败时，按实测余量另选一次接带点。
// 使用：原始带路和机队已经落位。边界：不搬原货物，不替换已通过的分配，不用试算结果代替最终派机与供电核验。
func accountFleetWithWarperRetry(ctx context.Context, req *Request, input ProductionRequest, catalog *placement.Catalog, actual *industryplan.PlanetActual) error {
	var blocked dispatchConflict
	err := measureLocalFreight(req, input, actual, &blocked)
	if probe := input.Options.compactProbe; probe != nil && blocked.slots != nil {
		if !probe.observed {
			probe.observe(ctx, req, input, catalog, blocked)
		}
		probe.observeMineCluster(ctx, req, input, catalog, blocked)
	}
	if err == nil || ctx.Err() != nil || actual.WarperFeed == nil || blocked.slots == nil {
		return err
	}
	if shiftWarpRelays(ctx, req, input, catalog, actual, blocked) {
		return nil
	}
	if stop := ctx.Err(); stop != nil {
		return stop
	}
	old := int(actual.WarperFeed.BuildingIndex)
	group := blocked.slots[fleetWarperItem]
	if group == nil || !group.active || len(group.sources) != 1 || group.sources[0].tower != old ||
		req.Objects[old].Module == "翘曲器补给" {
		return err
	}
	port := slices.IndexFunc(req.localPorts, func(p build.BoundaryPort) bool { return p.Kind == warperFeed && p.BuildingIndex == old })
	if port < 0 || math.Abs(group.rate-req.localPorts[port].RatePerMinute) > fleetEpsilon {
		return err
	}
	// 仅在单一补给网络上试换。实物货物也走同一槽时，不能将额外中继量当作船用补给转移。
	var demand float64
	for _, sink := range group.sinks {
		demand += sink.rate
	}
	if math.Abs(demand-group.rate) > fleetEpsilon {
		return err
	}
	without := maps.Clone(blocked.fleet)
	without[old] -= group.sources[0].load
	affected := blocked.fleet[old] > 99
	for _, sink := range group.sinks {
		without[sink.tower] -= sink.load
		affected = affected || blocked.fleet[sink.tower] > 99 && without[sink.tower] <= 99
	}
	other := maps.Clone(blocked.slots)
	delete(other, fleetWarperItem)
	if !affected {
		return err
	}
	// 拆掉补给负荷后，另有货种仍超限时也应让出已经过载的共用塔。
	// 只有实际移槽并重测才能把退件交给工序分流，不用扣除后的估算值充当凭证。
	otherBlocked := mixedLocalDispatch(other, without) == nil
	if otherBlocked && without[old] <= 99 {
		return err
	}
	// 一源逐个供给原有派船塔。只要新供方能派机，补给本身就能闭合，其余货物仍须各有一侧可派机。
	projected := maps.Clone(without)
	fits := func(index int, pos Position) bool {
		load := without[index]
		for _, sink := range group.sinks {
			arc := ilsDroneArc(pos, req.Objects[sink.tower].First)
			add := sink.rate / float64(input.Options.DroneCargo) * droneTripMinutes(arc, input.Options.DroneSpeed)
			load += add
			projected[sink.tower] = without[sink.tower] + add
		}
		return load <= 99 && (otherBlocked || mixedLocalDispatch(other, projected) != nil)
	}
	assigned := map[int]bool{}
	for _, t := range actual.Fleet {
		assigned[int(t.BuildingIndex)] = true
	}
	belt, beltErr := transport.BeltCapacityPerMinute(max(1, input.Options.Setting.BeltLv))
	if beltErr != nil {
		return err
	}
	index := selectWarperFeed(req, assigned, group.sinks, int(math.Ceil(req.localPorts[port].RatePerMinute/belt)), fits)
	count := len(req.Objects)
	if index < 0 {
		if catalog == nil {
			return err
		}
		if limit := input.Options.MiningStationLimit; limit > 0 {
			for _, o := range req.Objects {
				if o.Building.ItemID == 2104 {
					limit--
				}
			}
			if limit <= 0 {
				return err
			}
		}
		pos, ok := req.stationGridSite(ctx, append(extendOccupancy(*req, catalog), req.minerals...), catalog, true)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !ok || !fits(count, pos) {
			return err
		}
		index = count
		tower := stationObject(nextObjectIndex(req.Objects), pos, fleetWarperItem, 1, 0, false)
		tower.Module = "翘曲器补给"
		req.Objects = append(req.Objects, tower)
	}
	before := &req.Objects[old].Building
	source := before.Parameters[6*stationSlot(before, fleetWarperItem):][:4]
	if index < count {
		after := &req.Objects[index].Building
		copy(after.Parameters[6*stationSlot(after, 0):], source)
	}
	saved := [4]int32(source)
	clear(source)
	req.localPorts[port].BuildingIndex = index
	if retry := accountLocalFreight(req, input, actual); retry != nil {
		var overload *industryplan.LocalFleetError
		if otherBlocked && errors.As(retry, &overload) && overload.Capacity == 100 && overload.ItemID != fleetWarperItem {
			err = retry
		}
		req.localPorts[port].BuildingIndex = old
		copy(source, saved[:])
		if index < count {
			after := &req.Objects[index].Building
			clear(after.Parameters[6*stationSlot(after, fleetWarperItem):][:4])
		}
		req.Objects = req.Objects[:count]
		return err
	}
	_, previous := warperFeedNotice(req, old)
	feed, notice := warperFeedNotice(req, index)
	actual.WarperFeed = &feed
	actual.Warnings = slices.DeleteFunc(actual.Warnings, func(s string) bool { return s == previous })
	actual.Warnings = append(actual.Warnings, notice)
	return nil
}
