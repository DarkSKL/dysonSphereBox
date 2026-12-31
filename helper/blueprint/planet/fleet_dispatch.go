package planet

// 文件职责：按实物供需槽分配船时与补给。使用：逐星配船及专用中继重排。边界：不得改变进出口合同。

import (
	"context"
	"fmt"
	"math"
	"slices"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/industryplan/search"
	"DysonSphereBox/helper/transport"
)

const fleetEpsilon = 1e-9

// DisableVesselAutoReplenishment 让新建星际塔由玩家按逐塔清单手放定量飞船。
// 用于施工蓝图收尾及已核验图纸的参数重编码，返回是否修改。[331] 为原版从角色背包自动补船的开关。
func DisableVesselAutoReplenishment(b *blueprint.Building) bool {
	if b.ItemID != 2104 || len(b.Parameters) != 2048 || b.Parameters[331] == 0 {
		return false
	}
	b.Parameters[331] = 0
	return true
}

type fleetFeed struct {
	building int32
	item     int
}

func (req *Request) addFleetFeed(building int32, item int, rate float64) {
	if req.exportFeeds == nil {
		req.exportFeeds = map[fleetFeed]float64{}
	}
	req.exportFeeds[fleetFeed{building, item}] += rate
}

// fleetHold 保存一座星际塔上各货物的船时。各槽共用一个总船位上限。
type fleetHold struct {
	object int
	used   float64
	load   []float64
	warp   bool  // 是否还需为已分配的远航保留一个翘曲器槽。
	opened uint8 // 本次增广在空位上创建的中继。原有槽位和接带口均不在此列。
}

type fleetSource struct{ object, slot int }

type fleetDispatch struct {
	req         *Request
	cargo       []industryplan.FleetCargo
	left        []float64
	groups      []warpGroup // 对应拆分后的 a.cargo，按货物和曲速区间共同占用塔位。
	holds       []fleetHold
	sources     map[int][]fleetSource
	rates       map[int]float64
	capacity    int
	singleCargo bool               // 独立派船时同塔仍允许同种货物供应多颗星球。
	pickupFirst bool               // 原供货塔无法承担配送时，按新增中继自行取货所需机位选址。
	separate    map[int][]int      // 按货物记录不能同塔发船的其它货物在 cargo 中的下标。
	excluded    map[fleetFeed]bool // 按施工对象下标记录不能新增的反向供需，配船和补进口分别计算。
	dedicated   []int              // 机位复核退回后，只对拖累本地机队的货物启用专用中继。
	// 首次补槽和退件后的专用中继选址共用真实供货带口与无人机科技。
	relaySources           map[int][]localDroneEndpoint
	relaySites             map[int][]relaySite
	droneLoads             map[fleetFeed]float64
	droneCargo, droneSpeed float64
}

func (a *fleetDispatch) dedicatedFor(item int) bool {
	return item > 0 && slices.Contains(a.dedicated, item)
}

// restrictReverseExports 职责：禁止把出口中继派到会反向打开无合同进口的塔。使用：识别全部实物塔后。
// 边界：已有直发带料、且另一货确为可转交本地派机的带口时，保留直发。配船后由 reserveInbound 重新签收整份进口。
func (a *fleetDispatch) restrictReverseExports(input ProductionRequest) {
	for _, pair := range input.Options.SeparateExportPairs {
		if pair[1] >= 0 {
			continue
		}
		out, in := pair[0], -pair[1]
		canRelay := !a.pickupFirst && slices.ContainsFunc(input.Plan.Inbound, func(c industryplan.InboundCargo) bool {
			return c.ItemID == in && c.Batches > 0 && c.RatePerMinute > 0
		}) && input.Options.DroneCargo > 0 && input.Options.DroneSpeed > 0
		for _, h := range a.holds {
			b := &a.req.Objects[h.object].Building
			n := stationSlot(b, in)
			if n < 0 || b.Parameters[n*6+2] != 2 || b.Parameters[n*6+3] <= 0 {
				continue
			}
			j := stationSlot(b, out)
			if canRelay && j >= 0 && b.Parameters[j*6+2] == 1 && b.Parameters[j*6+1] != 2 &&
				a.req.exportFeeds[fleetFeed{b.Index, out}] > 0 && b.Parameters[n*6+1] == 2 &&
				a.req.directImports[fleetFeed{int32(h.object), in}] == 0 {
				connected := false
				for _, p := range a.req.localPorts {
					if p.Kind == "external-input" && int32(p.BuildingIndex) == b.Index && p.ItemID == in && p.RatePerMinute > 0 {
						connected = true
						break
					}
				}
				if connected {
					continue
				}
			}
			if a.excluded == nil {
				a.excluded = map[fleetFeed]bool{}
			}
			a.excluded[fleetFeed{int32(h.object), out}] = true
		}
	}
}

// dispatchFleet 在真实货槽上求可行配船。先仅使用现有远供槽，再利用可接货的空槽，均不足才新建转运塔。
func dispatchFleet(ctx context.Context, req *Request, input ProductionRequest, catalog *placement.Catalog) ([]industryplan.FleetStation, error) {
	return dispatchFleetReserved(ctx, req, input, catalog, nil)
}

// dispatchFleetReserved 额外记录本轮从空槽开出的纯补给，不改变原有中继或交付槽。
func dispatchFleetReserved(ctx context.Context, req *Request, input ProductionRequest, catalog *placement.Catalog, reserved sailingWarperSlots) ([]industryplan.FleetStation, error) {
	a := fleetDispatch{req: req, cargo: input.Plan.OutboundFleet, capacity: input.Plan.VesselsPerStation, sources: map[int][]fleetSource{}, rates: map[int]float64{}, dedicated: input.Options.dedicatedRelays}
	if err := a.orbitGroups(input.Plan); err != nil {
		return nil, err
	}
	a.singleCargo = input.Options.SingleVesselCargo
	a.pickupFirst = input.Options.PreferDirectInbound
	if a.capacity == 0 {
		a.capacity = 10
	}
	if a.capacity < 1 || a.capacity > 10 {
		return nil, fmt.Errorf("每座星际塔的配船上限须在 1 至 10 艘之间")
	}
	if len(input.Options.SeparateExportPairs) > 0 {
		a.separate = make(map[int][]int)
		for _, pair := range input.Options.SeparateExportPairs {
			if pair[1] < 0 {
				continue
			}
			for j, c := range a.cargo {
				if c.ItemID == pair[0] {
					a.separate[pair[1]] = append(a.separate[pair[1]], j)
				} else if c.ItemID == pair[1] {
					a.separate[pair[0]] = append(a.separate[pair[0]], j)
				}
			}
		}
	}
	beltFeeds := map[fleetFeed]bool{}
	for _, object := range req.Objects {
		b := object.Building
		if b.ItemID >= 2001 && b.ItemID <= 2003 && b.OutputObjIdx >= 0 && len(b.Parameters) > 0 && b.Parameters[0] > 0 {
			beltFeeds[fleetFeed{b.OutputObjIdx, int(b.Parameters[0])}] = true
		}
	}
	for i := range req.Objects {
		b := &req.Objects[i].Building
		var slots int
		switch b.ItemID {
		case 2104:
			slots = 5
		case 2103:
			slots = 4
		case 2316:
			slots = 1
		default:
			continue
		}
		if len(b.Parameters) < slots*6 {
			continue
		}
		if b.ItemID == 2104 {
			a.addHold(i)
		}
		for n := 0; n < slots; n++ {
			p := b.Parameters[n*6:]
			// 保留制造、采矿及入站中转原有的本地供给；纯远供只有实体带送入才可开放本地供给。
			item := int(p[0])
			key := fleetFeed{b.Index, item}
			if item > 0 && p[3] > 0 && (p[1] == 1 || p[1] == 0 && p[2] == 1 && (beltFeeds[key] || req.exportFeeds[key] > 0)) {
				a.sources[item] = append(a.sources[item], fleetSource{i, n})
			}
		}
	}
	a.restrictReverseExports(input)
	// 保留原塔上的本供带口，只禁止本轮再给它配船。中继仍按已有启用、派机与逐站补能规则施工。
	for _, item := range input.Options.RelayExports {
		if a.excluded == nil {
			a.excluded = map[fleetFeed]bool{}
		}
		for _, s := range a.sources[item] {
			a.excluded[fleetFeed{int32(s.object), item}] = true
		}
	}
	for _, port := range input.Plan.Ports {
		if port.Kind == "export" {
			a.rates[port.ItemID] += port.RatePerMinute
		}
	}
	for _, c := range a.cargo {
		if c.WarperRatePerMinute < 0 || math.IsNaN(c.WarperRatePerMinute) || math.IsInf(c.WarperRatePerMinute, 0) ||
			input.Plan.WarpDisabled && c.WarperRatePerMinute > 0 {
			return nil, &Error{PlanetID: req.PlanetID, Item: c.ItemID, Code: "PLANET_FLEET_ROUTE", Message: "航线翘曲器消耗无效或与曲速开关不一致"}
		}
		if c.ItemID <= 0 || c.VesselLoad <= 0 || math.IsNaN(c.VesselLoad) || math.IsInf(c.VesselLoad, 0) {
			return nil, fmt.Errorf("星球 %d 的货物船时无效", req.PlanetID)
		}
		if a.rates[c.ItemID] <= 0 {
			return nil, &Error{PlanetID: req.PlanetID, Item: c.ItemID, Code: "PLANET_FLEET_ROUTE", Message: "发货船时缺少对应的实际出口合同"}
		}
		a.left = append(a.left, c.VesselLoad)
	}
	var sites stationSites
	for {
		for _, allowSlot := range []bool{false, true} {
			// 已有远供槽足够时无需扫描本地端口。只有首次需要新中继才准备机位预算。
			if allowSlot && a.relaySources == nil && input.Options.DroneCargo > 0 && input.Options.DroneSpeed > 0 &&
				slices.ContainsFunc(a.left, func(load float64) bool { return load > fleetEpsilon }) {
				a.droneCargo, a.droneSpeed = float64(input.Options.DroneCargo), input.Options.DroneSpeed
				a.collectRelaySources(input)
				if input.Options.NearbyFreight {
					if err := a.reserveSpareInboundBelts(ctx, input); err != nil {
						return nil, err
					}
				}
			}
			for i := range a.cargo {
				for a.left[i] > fleetEpsilon {
					if err := search.Checkpoint(ctx); err != nil {
						return nil, err
					}
					if !a.augment(i, allowSlot) {
						break
					}
				}
			}
		}
		i := slices.IndexFunc(a.left, func(v float64) bool { return v > fleetEpsilon })
		if i < 0 {
			break
		}
		item := a.cargo[i].ItemID
		if !a.enableSource(item, -1) {
			return nil, &Error{PlanetID: req.PlanetID, Item: item, Code: "PLANET_FLEET_ROUTE", Message: "现有发货船位不足，新增转运塔没有可实际接货的本地供给槽"}
		}
		var relay *fleetDispatch
		// 实测退件后进口已拆到独立塔。新增的出口中继也要靠近原供货口，
		// 否则按网格顺序补塔可能把整批货物派到星球另一侧，挤占原机位和供电。
		if a.dedicatedFor(item) || a.singleCargo || input.Options.RepairFreightBlocks && input.Options.IsolateInbound {
			relay = &a
		}
		pos, ok := sites.take(ctx, req, catalog, relay, item)
		if !ok {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return nil, &Error{PlanetID: req.PlanetID, Item: item, Code: "PLANET_FLEET_SITE", Message: fmt.Sprintf("物品 %d 还缺 %.3f 艘的发货船位，找不到满足间距的新塔落点", item, a.left[i])}
		}
		tower := stationObject(nextObjectIndex(req.Objects), pos, item, 2, 1, false)
		tower.Module = "船队转运"
		req.Objects = append(req.Objects, tower)
		a.addHold(len(req.Objects) - 1)
		a.reserveRelay(len(req.Objects)-1, item)
	}
	var stations []industryplan.FleetStation
	for _, h := range a.holds {
		a.releaseUnusedRelays(h)
		if h.used <= fleetEpsilon {
			continue
		}
		object := req.Objects[h.object]
		// 往返次数、翘曲器及供电均按满船货物计算。只将本张蓝图实际配船的塔设为满载起运。
		if len(object.Building.Parameters) <= 327 {
			return nil, &Error{PlanetID: req.PlanetID, Code: "PLANET_FLEET_ROUTE", Message: "发货塔缺少远程起运量参数"}
		}
		object.Building.Parameters[327] = 100
		ships := int(math.Ceil(h.used))
		if ships > a.capacity && h.used <= float64(a.capacity)+fleetEpsilon {
			ships = a.capacity
		}
		if ships > a.capacity {
			return nil, fmt.Errorf("运输塔 %d 的货物超过共享船位上限", object.Building.Index)
		}
		row := industryplan.FleetStation{BuildingIndex: int32(h.object), Longitude: math.Remainder(object.First.Longitude, 2*math.Pi) * 180 / math.Pi, Latitude: object.First.Latitude * 180 / math.Pi, Vessels: ships}
		for i, load := range h.load {
			if load > 0 {
				cargo := a.cargo[i]
				share := load / cargo.VesselLoad
				cargo.WarperRatePerMinute *= share
				if len(a.groups) != 0 && a.groups[i].split && !isLocalRelay(&object.Building, cargo.ItemID) {
					// 同货的远近航线平均耗时不同。用已分配的组内货量核销直供带，不能按整货船时倒算。
					cargo.DirectRatePerMinute = a.groups[i].rate * share
					feed := req.exportFeeds[fleetFeed{object.Building.Index, cargo.ItemID}]
					if !(feed > 0 && !math.IsInf(feed, 0) && cargo.DirectRatePerMinute > 0 && (cargo.DirectRatePerMinute <= feed || sailingEqual(cargo.DirectRatePerMinute, feed))) {
						return nil, fmt.Errorf("塔 %d 物品 %d 分航向直供量 %.6g/min 超过已核出带量 %.6g/min", object.Building.Index, cargo.ItemID, cargo.DirectRatePerMinute, feed)
					}
				}
				cargo.VesselLoad = load
				row.Cargo = append(row.Cargo, cargo)
			}
		}
		if h.warp {
			if err := reserved.reserve(req, h.object, input.Options.DroneCargo); err != nil {
				return nil, err
			}
		}
		stations = append(stations, row)
	}
	if limit := input.Plan.FleetStationLimit; limit > 0 && len(stations) > limit {
		return nil, &Error{PlanetID: req.PlanetID, Code: "PLANET_FLEET_ROUTE", Message: fmt.Sprintf("实际配船需 %d 座发货塔，超过设定的 %d 座上限", len(stations), limit)}
	}
	return stations, nil
}

// collectRelaySources 职责：给需要补槽的中继找出真实供货带口及其上界；使用：首次分配和退件后的重排；
// 边界：保留将被开启为本供的直发槽，新塔仍由完整施工核算机位与电耗。
func (a *fleetDispatch) collectRelaySources(input ProductionRequest) {
	a.relaySources = map[int][]localDroneEndpoint{}
	a.droneLoads = map[fleetFeed]float64{}
	slots := localFreightSlots(a.req, input.Plan, &industryplan.PlanetActual{}, int(a.droneCargo))
	// 已经供矿、进料或发货的塔只有剩余机位可供中继使用。此处不写整星派机参数。
	for item, group := range slots {
		rate := group.transferRate()
		if group.unknown || rate <= fleetEpsilon {
			continue
		}
		reserve := func(points, peers []localDroneEndpoint) {
			for _, point := range points {
				key := fleetFeed{a.req.Objects[point.tower].Building.Index, item}
				a.droneLoads[key] += localDispatchLoad(a.req, point, peers, rate, a.droneCargo, a.droneSpeed)
			}
		}
		reserve(group.sources, group.sinks)
		reserve(group.sinks, group.sources)
	}
	for _, cargo := range a.cargo {
		item := cargo.ItemID
		seen := map[int]bool{}
		if group := slots[item]; group != nil {
			a.relaySources[item] = slices.Clone(group.sources)
			for _, point := range group.sources {
				seen[point.tower] = true
			}
		}
		for _, source := range a.sources[item] {
			if seen[source.object] {
				continue
			}
			seen[source.object] = true
			// 走带但还未开放本地供给的槽也会参加实际配送。未知的带口量按本品出口总量估算。
			a.relaySources[item] = append(a.relaySources[item], localDroneEndpoint{tower: source.object, rate: a.rates[item]})
		}
	}
}

// reserveRelay 将已开的中继槽计入后续选址。一个供货口面对多个转运塔时，同一批出带量只按最远一趟预留。
func (a *fleetDispatch) reserveRelay(tower, item int) {
	if len(a.relaySources[item]) == 0 {
		return
	}
	rate := a.rates[item]
	receiver := a.req.Objects[tower]
	a.droneLoads[fleetFeed{receiver.Building.Index, item}] = localDispatchLoad(a.req, localDroneEndpoint{tower: tower, rate: rate}, a.relaySources[item], rate, a.droneCargo, a.droneSpeed)
	for _, source := range a.relaySources[item] {
		sender := a.req.Objects[source.tower]
		key := fleetFeed{sender.Building.Index, item}
		trip := droneTripMinutes(ilsDroneArc(sender.First, receiver.First), a.droneSpeed)
		a.droneLoads[key] = max(a.droneLoads[key], min(source.rate, rate)/a.droneCargo*trip)
	}
}

// canReuseRelaySlot 职责：预判中继取货的往返机位；使用：普通补槽优先近塔，专用中继排除已知超额的塔位；
// 边界：不关闭现有带口，既有槽不可复用时尝试真实新塔，最终仍核算所有货种的共享机位。
func (a *fleetDispatch) canReuseRelaySlot(tower, item int) bool {
	if len(a.relaySources[item]) == 0 {
		return true
	}
	rate := a.rates[item]
	load := localDispatchLoad(a.req, localDroneEndpoint{tower: tower, rate: rate}, a.relaySources[item], rate, a.droneCargo, a.droneSpeed)
	b := &a.req.Objects[tower].Building
	for n := range 5 {
		if other := int(b.Parameters[n*6]); other > 0 && other != item {
			load += a.droneLoads[fleetFeed{b.Index, other}]
		}
	}
	return math.Ceil(load)+1 <= 100
}

func (a *fleetDispatch) addHold(object int) {
	a.holds = append(a.holds, fleetHold{object: object, load: make([]float64, len(a.cargo))})
}

// source 只从补塔前已经存在的物料来源取货，不能让新塔彼此充当来源。
func (a *fleetDispatch) source(item, except int) (fleetSource, bool) {
	for _, s := range a.sources[item] {
		if s.object != except {
			return s, true
		}
	}
	return fleetSource{}, false
}

func (a *fleetDispatch) enableSource(item, except int) bool {
	found := false
	for _, s := range a.sources[item] {
		if s.object != except {
			a.req.Objects[s.object].Building.Parameters[s.slot*6+1] = 1
			found = true
		}
	}
	return found
}

// room 限制多源物品从直连生产塔可调度的船时。转运塔可用无人机汇集各来源；
// 生产塔只能发自己的出带量，同货多来源时按每条航线同比例安排直发。
func (a *fleetDispatch) room(h *fleetHold, i, n int) float64 {
	c := a.cargo[i]
	b := &a.req.Objects[h.object].Building
	p := b.Parameters[n*6:]
	limit := c.VesselLoad
	if p[0] != 0 && p[1] != 2 {
		split := len(a.groups) > 0 && a.groups[i].split
		if _, other := a.source(c.ItemID, h.object); other || split {
			rate := a.req.exportFeeds[fleetFeed{b.Index, c.ItemID}]
			demand := a.rates[c.ItemID]
			if split {
				demand = a.groups[i].rate
			}
			limit *= min(1, rate/demand)
		}
	}
	return max(0, limit-h.load[i])
}

// slot 返回已有远供槽，或在允许调整时返回能安全启用的槽。相同物品的既有远需和已有带口保持原角色。
func (a *fleetDispatch) slot(h *fleetHold, cargo industryplan.FleetCargo, allowSlot bool) (int, bool) {
	b := &a.req.Objects[h.object].Building
	item := cargo.ItemID
	if a.excluded != nil && a.excluded[fleetFeed{int32(h.object), item}] {
		return 0, false
	}
	if a.singleCargo && h.used > fleetEpsilon {
		for i, load := range h.load {
			if load > 0 && a.cargo[i].ItemID != item {
				return 0, false
			}
		}
	}
	// 空槽、新中转和原有远供都按实际配船核对。未分到船时的空闲远供在施工收尾统一关闭。
	for _, other := range a.separate[item] {
		if h.load[other] > 0 {
			return 0, false
		}
	}
	n := stationSlot(b, item)
	if n < 0 && !allowSlot {
		return 0, false
	}
	if (h.warp || cargo.WarperRatePerMinute > 0) && !fitsFleetWarper(b, item, n) {
		return 0, false
	}
	if n >= 0 {
		p := b.Parameters[n*6:]
		if p[3] <= 0 || p[2] == 2 {
			return 0, false
		}
		if p[2] == 1 {
			if p[1] == 1 {
				return n, true
			}
			if p[1] == 2 {
				if a.dedicatedFor(item) && hasOtherLocalCargo(b, item) {
					return 0, false
				}
				_, ok := a.source(item, h.object)
				return n, ok
			}
			for _, s := range a.sources[item] {
				if s.object == h.object && s.slot == n {
					return n, true
				}
			}
			return 0, false
		}
		if allowSlot && p[1] == 1 {
			return n, true
		}
		// 现有本地需求槽可能要给本塔连接的生产或能源设施供料，不改成发货塔。
		return 0, false
	}
	if allowSlot {
		if a.dedicatedFor(item) && (hasOtherLocalCargo(b, item) || !a.canReuseRelaySlot(h.object, item)) {
			return 0, false
		}
		for _, isolated := range a.dedicated {
			if isolated != item && isLocalRelay(b, isolated) {
				return 0, false
			}
		}
		if _, ok := a.source(item, h.object); ok {
			for n := range 5 {
				if b.Parameters[n*6] == 0 {
					return n, true
				}
			}
		}
	}
	return 0, false
}

// hasOtherLocalCargo 只将供需槽视作会消耗同一塔的本地机位，保留无本地运输的直接远供。
func hasOtherLocalCargo(b *blueprint.Building, item int) bool {
	for n := range 5 {
		p := b.Parameters[n*6:]
		if p[0] > 0 && int(p[0]) != item && (p[1] == 1 || p[1] == 2) {
			return true
		}
	}
	return false
}

// isLocalRelay 区分本需远供中继与沿传送带直接上船的本供远供塔。
func isLocalRelay(b *blueprint.Building, item int) bool {
	n := stationSlot(b, item)
	return n >= 0 && b.Parameters[n*6+1] == 2 && b.Parameters[n*6+2] == 1
}

// releaseUnusedRelays 撤销增广时临时占用、最终整项船时已转出的空位。
// 同物品可能分航程，必须确认各组均无船。原有转运塔和接带口不在增广新建槽的登记范围内。
func (a *fleetDispatch) releaseUnusedRelays(h fleetHold) {
	if h.opened == 0 {
		return
	}
	b := &a.req.Objects[h.object].Building
	for n := range 5 {
		if h.opened&(1<<n) == 0 {
			continue
		}
		p := b.Parameters[n*6 : n*6+6]
		if p[0] <= 0 || p[1] != 2 || p[2] != 1 {
			continue
		}
		inUse := false
		for j, cargo := range a.cargo {
			if cargo.ItemID == int(p[0]) && h.load[j] > 0 {
				inUse = true
				break
			}
		}
		if !inUse {
			clear(p)
		}
	}
}

// augment 沿货物→可发该货的塔→该塔已承担的其他货物找增广路。满塔上的货可挪到兼容的余量塔，避免贪心重复占用船位。
func (a *fleetDispatch) augment(first int, allowSlot bool) bool {
	parentCargo := make([]int, len(a.cargo))
	parentTower := make([]int, len(a.holds))
	for i := range parentCargo {
		parentCargo[i] = -1
	}
	for j := range parentTower {
		parentTower[j] = -1
	}
	parentCargo[first] = -2
	queue := []int{first}
	last := -1
	for len(queue) > 0 && last < 0 {
		i := queue[0]
		queue = queue[1:]
		fallback := -1
		for j := range a.holds {
			h := &a.holds[j]
			if parentTower[j] >= 0 || !a.compatibleGroup(h, i) {
				continue
			}
			n, ok := a.slot(h, a.cargo[i], allowSlot)
			if !ok || a.room(h, i, n) <= fleetEpsilon {
				continue
			}
			parentTower[j] = i
			if float64(a.capacity)-h.used > fleetEpsilon {
				// 空槽会新增本地配送。优先用能装下同等船时且预计机位够用的塔。
				// 没有合适替代时保留原选择，供方派机或混合派机仍可能通过实物复核。
				if allowSlot && a.req.Objects[h.object].Building.Parameters[n*6] == 0 &&
					!a.canReuseRelaySlot(h.object, a.cargo[i].ItemID) {
					if fallback < 0 {
						fallback = j
					}
					continue
				}
				if fallback >= 0 {
					// 预判只改变同等船位内的选址，不能为了近塔再启用一座发船站。
					prior := &a.holds[fallback]
					needed := min(a.left[first], float64(a.capacity)-prior.used)
					if prior.used > fleetEpsilon && h.used <= fleetEpsilon ||
						min(a.room(h, i, n), float64(a.capacity)-h.used)+fleetEpsilon < needed {
						continue
					}
				}
				last = j
				break
			}
			for k, v := range h.load {
				if v > fleetEpsilon && parentCargo[k] == -1 {
					parentCargo[k] = j
					queue = append(queue, k)
				}
			}
		}
		if last < 0 {
			last = fallback
		}
	}
	if last < 0 {
		return false
	}
	flow := min(a.left[first], float64(a.capacity)-a.holds[last].used)
	for j := last; ; {
		i := parentTower[j]
		n, _ := a.slot(&a.holds[j], a.cargo[i], allowSlot)
		flow = min(flow, a.room(&a.holds[j], i, n))
		if i == first {
			break
		}
		j = parentCargo[i]
		flow = min(flow, a.holds[j].load[i])
	}
	for j := last; ; {
		i := parentTower[j]
		h := &a.holds[j]
		item := a.cargo[i].ItemID
		n, _ := a.slot(h, a.cargo[i], allowSlot)
		p := a.req.Objects[h.object].Building.Parameters[n*6:]
		if p[0] == 0 {
			capacity, _ := transport.StationItemCapacity(2104)
			// 仅完整空槽可在后续还原，保留旧模板的附加设置。
			if [6]int32(p[:6]) == [6]int32{} {
				h.opened |= 1 << n
			}
			p[0], p[1], p[2], p[3] = int32(item), 2, 1, int32(capacity)
			a.reserveRelay(h.object, item)
		} else {
			p[2] = 1
		}
		if p[1] == 2 {
			a.enableSource(item, h.object)
		}
		h.load[i] += flow
		h.used += flow
		h.warp = h.warp || a.cargo[i].WarperRatePerMinute > 0
		if i == first {
			break
		}
		j = parentCargo[i]
		prior := &a.holds[j]
		prior.load[i] -= flow
		prior.used -= flow
		if prior.load[i] == 0 && a.cargo[i].WarperRatePerMinute > 0 {
			prior.warp = false
			for k, load := range prior.load {
				if load > 0 && a.cargo[k].WarperRatePerMinute > 0 {
					prior.warp = true
					break
				}
			}
		}
	}
	a.left[first] -= flow
	return true
}

// fleetImportSlots 核对新建蓝图中有可存货的真实星际远需槽，不把本地槽或其他货物的空仓算作收货端。
func fleetImportSlots(objects []Object, ports []industryplan.Port, planetID int64) error {
	have := map[int]bool{}
	for _, o := range objects {
		b := o.Building
		if b.ItemID != 2104 || len(b.Parameters) < 30 {
			continue
		}
		for n := range 5 {
			p := b.Parameters[n*6:]
			if p[2] == 2 && p[3] > 0 {
				have[int(p[0])] = true
			}
		}
	}
	for _, p := range ports {
		if p.Kind == "import" && p.RatePerMinute > 0 && !have[p.ItemID] {
			return &Error{PlanetID: planetID, Item: p.ItemID, Code: "PLANET_FLEET_ROUTE", Message: "实际蓝图中没有这种货物的远程需求库存槽"}
		}
	}
	return nil
}
