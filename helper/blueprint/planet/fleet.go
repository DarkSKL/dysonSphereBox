package planet

// 文件职责：为逐星船队估算补齐真实星际塔；使用：制造、采矿、收货和能源实体落位后；边界：只增加运输设施，不增加端口吞吐，逐航线船队分配仍需在游戏内确认。

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"

	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/industryplan/search"
)

// splitExportRelay 职责：识别从禁连的直发塔挪出的本需远供中继。使用：本轮实测机位超额后。
// 边界：另一货必须确实有带料直发船单，不能因为列在禁连对里就把两货全部改为专用中继。
func splitExportRelay(req *Request, fleet []industryplan.FleetStation, pairs [][2]int, item int) bool {
	for _, pair := range pairs {
		other := pair[0]
		if item == pair[0] {
			other = pair[1]
		} else if item != pair[1] {
			continue
		}
		var direct, relay bool
		for _, station := range fleet {
			b := &req.Objects[station.BuildingIndex].Building
			for _, c := range station.Cargo {
				if c.VesselLoad <= 0 {
					continue
				}
				if c.ItemID == item && isLocalRelay(b, item) {
					relay = true
				}
				if c.ItemID == other && !isLocalRelay(b, other) && req.exportFeeds[fleetFeed{b.Index, other}] > 0 {
					direct = true
				}
			}
			if direct && relay {
				return true
			}
		}
	}
	return false
}

// appendCommissionedFleet 先沿用原有共享船槽。仅实际机位证明超限时，从同一布局重新分配专用中继。
func appendCommissionedFleet(ctx context.Context, req *Request, input ProductionRequest, catalog *placement.Catalog, actual *industryplan.PlanetActual) error {
	run := func(input ProductionRequest) error {
		if err := appendFleetStations(ctx, req, input, catalog, actual); err != nil {
			return err
		}
		if err := finishLocalStock(ctx, req, input, catalog, actual); err != nil {
			return err
		}
		return accountFleetWithWarperRetry(ctx, req, input, catalog, actual)
	}
	if len(input.Plan.OutboundFleet) == 0 || input.Options.DroneCargo <= 0 || input.Options.DroneSpeed <= 0 {
		return run(input)
	}
	// 固定工地因机位或负荷退件时，仍先从原带口直发。余量按货种就近开中继，
	// 避免把有空槽但离产地很远的塔当成免费转运。船时和补给照实复核。
	if input.Options.NearbyFreight {
		input.Options.dedicatedRelays = make([]int, 0, len(input.Plan.OutboundFleet))
		for _, out := range input.Plan.OutboundFleet {
			input.Options.dedicatedRelays = append(input.Options.dedicatedRelays, out.ItemID)
		}
	} else if o := input.Options; o.movingCompactModule() && o.CompactFleet.Mine != nil && len(o.dedicatedRelays) == 0 {
		// 只有接矿工区重排需要沿用实测中继隔离顺序。不得让后续追加写入获选图的切片。
		input.Options.dedicatedRelays = slices.Clone(o.CompactFleet.Mine.Relays)
	}
	// 试排会修改物流设备参数、追加塔、登记本星补给流和更新实际派机回执。
	params := map[int][]int32{}
	count, localCount := len(req.Objects), len(req.localPorts)
	for i, o := range req.Objects {
		switch o.Building.ItemID {
		case 2103, 2104, 2316:
			params[i] = slices.Clone(o.Building.Parameters)
		}
	}
	prior := *actual
	err := run(input)
	var failed *industryplan.LocalFleetError
	if err == nil || ctx.Err() != nil || !errors.As(err, &failed) || failed.Capacity != 100 || failed.ItemID <= 0 {
		return err
	}
	hasRelay := func(item int, shared bool) bool {
		for _, o := range req.Objects {
			if o.Building.ItemID == 2104 && isLocalRelay(&o.Building, item) && (!shared || hasOtherLocalCargo(&o.Building, item)) {
				return true
			}
		}
		return false
	}
	relay := func(failure *industryplan.LocalFleetError) int {
		if failure.RelayItem > 0 {
			return failure.RelayItem
		}
		return failure.ItemID
	}
	first := relay(failed)
	if !hasRelay(first, false) {
		return err
	}
	restore := func() {
		req.Objects = req.Objects[:count]
		req.localPorts = req.localPorts[:localCount]
		for i, p := range params {
			req.Objects[i].Building.Parameters = slices.Clone(p)
		}
		*actual = prior
		req.dronePowerMW, req.droneChargingMW = 0, nil
	}
	// 普通试排仍保留两种专用中继。固定工地拆分派船或收发塔后，原有空槽的
	// 机位预算可能相继改变。只为实测超限的相关中继各试一次，不扩大无关货物的搜索。
	pairs := input.Options.SeparateExportPairs
	fallback := err
	ordinary := 0
	item := first
	for {
		isSplit := splitExportRelay(req, actual.Fleet, pairs, item)
		if !isSplit && input.Options.RepairFreightBlocks && hasRelay(item, true) {
			isSplit = input.Options.SingleVesselCargo || slices.ContainsFunc(pairs, func(p [2]int) bool {
				return p[0] == item && p[1] < 0
			})
		}
		if !isSplit {
			ordinary++
		}
		if ordinary > 2 || item <= 0 || slices.Contains(input.Options.dedicatedRelays, item) ||
			!isSplit && !hasRelay(item, len(input.Options.dedicatedRelays) != 0) {
			restore()
			return fallback
		}
		restore()
		input.Options.dedicatedRelays = append(input.Options.dedicatedRelays, item)
		retry := run(input)
		if retry == nil {
			break
		}
		var next *industryplan.LocalFleetError
		local := errors.As(retry, &next)
		if len(pairs) > 0 {
			// 拆塔时要保留最终退件的工地、塔号与实际超额，不能回报已解决的首个冲突。
			fallback = fmt.Errorf("专用中继 %v 重排失败：%w", input.Options.dedicatedRelays, retry)
		} else if len(input.Options.dedicatedRelays) == 1 && local && next.Required < failed.Required {
			fallback = retry
		} else if local && input.Plan.MaterialQuote() && next.Capacity == failed.Capacity && next.SharedMineOutput(input.Plan) > 0 {
			// 后续中继解除了原瓶颈。若剩下的制造共塔更轻，优先按这次实测的带口修复。
			var priorFailure *industryplan.LocalFleetError
			if errors.As(fallback, &priorFailure) && priorFailure.RelayItem > 0 && next.Required < priorFailure.Required {
				fallback = retry
			}
		}
		if ctx.Err() != nil || !local || next.Capacity != 100 || len(pairs) == 0 && !input.Options.SingleVesselCargo && ordinary == 2 {
			restore()
			return fallback
		}
		item = relay(next)
	}
	if limit := input.Options.MiningStationLimit; limit > 0 {
		count := 0
		for _, o := range req.Objects {
			if o.Building.ItemID == 2104 {
				count++
			}
		}
		if count > limit {
			restore()
			if len(pairs) > 0 {
				return fmt.Errorf("拆分发货中继需 %d 座星际物流站，超过 %d 座上限", count, limit)
			}
			return err
		}
	}
	ids := fmt.Sprint(first)
	for _, other := range input.Options.dedicatedRelays[1:] {
		ids += fmt.Sprintf("、%d", other)
	}
	actual.Warnings = append(actual.Warnings, fmt.Sprintf("物品 %s 已改用独立的本地接货中继或原有直供塔，重新核对本地机位、远程货槽及发船上限。", ids))
	return nil
}

// appendFleetStations 在矿区、制造和接驳完成后，按实际远供槽、货物船时与每塔共享船位分配出航船队。
func appendFleetStations(ctx context.Context, req *Request, input ProductionRequest, catalog *placement.Catalog, actual ...*industryplan.PlanetActual) error {
	if len(input.Plan.OutboundFleet) == 0 && input.Plan.VesselCount > 0 {
		// 旧单货合同的全部船时都有唯一归属；多货合同须重新从逐航线船时生成。
		item := 0
		for _, p := range input.Plan.Ports {
			if p.Kind != "export" || p.RatePerMinute <= 0 {
				continue
			}
			if item != 0 && item != p.ItemID {
				return &Error{PlanetID: req.PlanetID, Code: "PLANET_FLEET_ROUTE", Message: "这份旧计划只有总船数。请重新规划，以便按每种货物的航线配船。"}
			}
			item = p.ItemID
		}
		if item == 0 {
			return &Error{PlanetID: req.PlanetID, Code: "PLANET_FLEET_ROUTE", Message: "这份计划列出了发货船队，但缺少对应的出口。请重新规划。"}
		}
		input.Plan.OutboundFleet = []industryplan.FleetCargo{{ItemID: item, VesselLoad: float64(input.Plan.VesselCount)}}
	}
	var fleet []industryplan.FleetStation
	if len(input.Plan.OutboundFleet) > 0 {
		var err error
		var reserved sailingWarperSlots
		if len(input.Options.SailingRoutes) > 0 && len(actual) > 0 {
			reserved = make(sailingWarperSlots)
		}
		fleet, err = dispatchFleetReserved(ctx, req, input, catalog, reserved)
		if err != nil {
			return err
		}
		var shares map[int32]map[int]map[int64]float64
		if len(input.Options.SailingRoutes) > 0 && len(actual) > 0 {
			shares = assignReservedSailings(ctx, req, input, actual[0], fleet, reserved)
			// 直供只处理没有中继的货种。两个分工互不覆盖，仍按共用船池扣减其它货物的船时。
			direct := assignDirectSailings(ctx, req, input, actual[0], fleet)
			if err := ctx.Err(); err != nil {
				return err
			}
			if shares == nil {
				shares = direct
			} else {
				for station, orders := range direct {
					if shares[station] == nil {
						shares[station] = orders
						continue
					}
					for item, rows := range orders {
						shares[station][item] = rows
					}
				}
			}
		}
		shares, err = signOrbitOrders(input.Plan, fleet, shares)
		if err != nil {
			return err
		}
		for _, a := range actual {
			a.Fleet = fleet
			a.SailingShares = shares
			a.WarperFeed = nil
		}
	}
	if err := reserveInbound(ctx, req, input, catalog, actual...); err != nil {
		return err
	}
	if err := appendFleetStationMinimum(ctx, req, input, catalog); err != nil {
		return err
	}
	if len(fleet) > 0 && !input.Plan.MaterialQuote() {
		closeUnassignedExports(req, input.Plan, fleet)
		if err := supplyFleetWarpers(ctx, req, input, catalog, fleet, actual...); err != nil {
			return err
		}
	}
	if input.Plan.VesselsPerStation > 0 {
		return fleetImportSlots(req.Objects, input.Plan.Ports, req.PlanetID)
	}
	return nil
}

// appendFleetStationMinimum 补齐进出口合同原定的总站数，兼容未带逐货船时的旧单星输入。
func appendFleetStationMinimum(ctx context.Context, req *Request, input ProductionRequest, catalog *placement.Catalog) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	existing := 0
	for _, object := range req.Objects {
		if object.Building.ItemID == 2104 {
			existing++
		}
	}
	missing := input.Plan.StationCount - existing
	if missing <= 0 {
		return nil
	}
	// 混合用途的远需槽已按交付和带路分别预留，另开同货中转会在逐塔分摊时挤占独立交付。
	// 这些槽的实装数已覆盖该货的整船下限；其余进出口仍按原总塔数补齐。
	mixed := map[int]bool{}
	for key := range req.directImports {
		mixed[key.item] = true
	}
	// 纯直通仓不经过本地配送。补齐合同塔数时仍用同种仓，不能把已签收的远需仓改成本需。
	pure := map[int]bool{}
	for _, c := range input.Plan.Inbound {
		if req.pureReceiving(c) {
			pure[c.ItemID] = true
		}
	}
	type slot struct{ item, remote int }
	seen := map[slot]bool{}
	var slots []slot
	for _, port := range input.Plan.Ports {
		if port.ItemID <= 0 || port.RatePerMinute <= 0 || port.Kind != "import" && port.Kind != "export" {
			continue
		}
		remote := 1
		if port.Kind == "import" {
			if mixed[port.ItemID] {
				continue
			}
			remote = 2
		}
		key := slot{port.ItemID, remote}
		if !seen[key] {
			seen[key] = true
			slots = append(slots, key)
		}
	}
	if len(slots) == 0 {
		return &Error{PlanetID: req.PlanetID, Code: "PLANET_FLEET_ROUTE", Message: "需要补充运输塔，但本星没有可配置的真实进出口物品"}
	}
	sort.Slice(slots, func(i, j int) bool {
		return slots[i].item < slots[j].item || slots[i].item == slots[j].item && slots[i].remote < slots[j].remote
	})
	var groups [][]slot
	for _, entry := range slots {
		group := -1
		for i, values := range groups {
			if len(values) >= 5 {
				continue
			}
			duplicate := false
			for _, value := range values {
				duplicate = duplicate || value.item == entry.item
			}
			if !duplicate {
				group = i
				break
			}
		}
		if group < 0 {
			groups = append(groups, nil)
			group = len(groups) - 1
		}
		groups[group] = append(groups[group], entry)
	}
	// 只与补塔前的实际生产/收货设备配对，不能靠新塔互相供需冒充原货物流。
	original := len(req.Objects)
	var sites stationSites
	for i := 0; i < missing; i++ {
		if err := search.Checkpoint(ctx); err != nil {
			return err
		}
		group := groups[i%len(groups)]
		for _, entry := range group {
			if entry.remote == 2 && pure[entry.item] {
				continue
			}
			paired := false
			for index := 0; index < original; index++ {
				building := &req.Objects[index].Building
				count := 0
				switch building.ItemID {
				case 2104:
					count = 5
				case 2103:
					count = 4
				case 2316:
					count = 1
				}
				if len(building.Parameters) < count*6 {
					continue
				}
				for n := 0; n < count; n++ {
					base := n * 6
					if int(building.Parameters[base]) != entry.item {
						continue
					}
					// 纯收货槽原先无需无人机；补塔后让它接收新进口塔的本地供给。
					if building.ItemID == 2104 && building.Parameters[base+1] == 0 && int(building.Parameters[base+2]) == entry.remote {
						building.Parameters[base+1] = int32(entry.remote)
					}
					paired = paired || int(building.Parameters[base+1]) == entry.remote
				}
			}
			if !paired {
				return &Error{PlanetID: req.PlanetID, Item: entry.item, Code: "PLANET_FLEET_ROUTE", Message: "补充运输塔缺少已有设备的相反本地供需槽，无法形成无人机转运"}
			}
		}
		position, ok := sites.take(ctx, req, catalog, nil, 0)
		if !ok {
			if err := ctx.Err(); err != nil {
				return err
			}
			return &Error{PlanetID: req.PlanetID, Code: "PLANET_FLEET_SITE", Message: fmt.Sprintf("缺少满足间距的运输塔落点，还需 %d 座", missing-i)}
		}
		first := group[0]
		station := stationObject(nextObjectIndex(req.Objects), position, first.item, 3-first.remote, first.remote, false)
		station.Module = "船队转运"
		for n, entry := range group {
			base := n * 6
			local := 3 - entry.remote
			if entry.remote == 2 && pure[entry.item] {
				local = 0
			}
			station.Building.Parameters[base], station.Building.Parameters[base+1], station.Building.Parameters[base+2], station.Building.Parameters[base+3] = int32(entry.item), int32(local), int32(entry.remote), station.Building.Parameters[3]
		}
		req.Objects = append(req.Objects, station)
	}
	return nil
}
