package planet

// 文件职责：根据实际塔槽、制造块净边界、矿机及电厂带路核验本地配送。飞船、仓储启动和塔待机另计。

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"

	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
)

type localDroneEndpoint struct {
	tower                                   int
	rate, arc, chargeArc, required, nearest float64
	load                                    float64 // 本槽独立派机量，共塔时再按塔号累加。
	chargeRate                              float64 // 仅用于空塔接电和派机充电，不能用作带路交付量。
}

type localCargoSlots struct {
	sources, sinks               []localDroneEndpoint
	sourceLimit, sinkLimit, rate float64
	active                       bool
	unknown                      bool
}

// localFreightSlots 将带路的每分钟实际流量对应到最后写入的本地槽；零净流的制造边界不会变成无人机货运。
func localFreightSlots(req *Request, plan industryplan.PlanetPlan, actual *industryplan.PlanetActual, cargo int) map[int]*localCargoSlots {
	type portKey struct {
		tower, item int
		supply      bool
	}
	rates := map[portKey]float64{}
	extra := map[portKey]float64{}
	relayRates := map[fleetFeed]float64{}
	for _, sink := range actual.InboundSinks {
		if sink.Relay {
			relayRates[fleetFeed{sink.BuildingIndex, sink.ItemID}] = sink.RatePerMinute
		}
	}
	var warpers float64
	for _, p := range req.localPorts {
		if p.Kind == warperFeed {
			warpers += p.RatePerMinute
		}
		k := portKey{p.BuildingIndex, p.ItemID, p.Kind != "external-input" && p.Kind != warperDemand}
		rates[k] += p.RatePerMinute
		if p.RatedPerMinute > p.RatePerMinute {
			extra[k] += p.RatedPerMinute - p.RatePerMinute
		}
	}
	for _, m := range req.mineCoverage {
		rates[portKey{m.BuildingIndex + 1, m.ItemID, true}] += m.RatePerMinute
	}
	limits := localContractLimits(req, plan, actual)
	dispatched := outboundRelayRates(req.Objects, plan, actual, limits)
	result := map[int]*localCargoSlots{}
	for i, o := range req.Objects {
		var count int
		switch o.Building.ItemID {
		case 2103:
			count = 4
		case 2104:
			count = 5
		case 2316:
			count = 1
		default:
			continue
		}
		if len(o.Building.Parameters) < count*6 {
			continue
		}
		for s := 0; s < count; s++ {
			p := o.Building.Parameters[6*s:]
			item, role := int(p[0]), p[1]
			if item <= 0 || role != 1 && role != 2 {
				continue
			}
			route := result[item]
			if route == nil {
				route = &localCargoSlots{}
				result[item] = route
			}
			key := portKey{i, item, role == 1}
			rate, known := rates[key]
			point := localDroneEndpoint{tower: i, nearest: math.Inf(1)}
			if known && role == 2 && p[2] != 2 && (limits[item] == nil || !limits[item].manual) {
				point.required = rate // 有真实出带需求且不能直接远程补库；这部分货必须由无人机送到。
			}
			if limit := limits[item]; limit != nil {
				// 只有本供远需与本需远供可将远程合同转成本地飞行；本需远需的进口直接进需方仓。
				if role == 1 && (!known || p[2] == 2) {
					bound := limit.made + limit.mined + limit.incoming
					if bound > 0 {
						route.sourceLimit = bound
						if known {
							rate += limit.incoming
						} else if p[2] == 2 && limit.incoming > 0 {
							// 仅收紧已按协议分流的新增槽。原中转、制造出带和矿源仍独立计量，
							// 多个中转槽的可派量由 transferRate 按整星供需再取交集。
							rate = limit.incoming
							if cap, ok := relayRates[fleetFeed{int32(i), item}]; ok {
								rate = min(rate, cap)
							}
						} else {
							rate = bound
						}
						known = true
					}
				} else if role == 2 && (!known || p[2] == 1) {
					bound := limit.used + limit.fuel + limit.outgoing + limit.stored
					if bound > 0 {
						route.sinkLimit = bound
						outgoing := limit.outgoing
						if assigned, ok := dispatched[fleetFeed{int32(i), item}]; ok {
							outgoing = assigned
						}
						if known {
							rate += outgoing
						} else if p[2] == 1 && outgoing > 0 {
							rate = outgoing
						} else {
							rate = bound
						}
						known = true
					}
				}
			}
			route.unknown = route.unknown || !known || int(p[3]) < cargo ||
				o.Building.ItemID != 2104 || o.Building.ModelIndex != 50 || len(o.Building.Parameters) != 2048 || o.First.Height != 0
			point.rate = rate
			if margin := extra[key]; rate > 0 && margin > 0 {
				point.chargeRate = rate + margin
			}
			if role == 1 {
				route.sources = append(route.sources, point)
			} else {
				route.sinks = append(route.sinks, point)
			}
		}
	}
	// 船用补给和作为货物的翘曲器可能同星共用本地物流。合同限额只覆盖生产和货运，两端各加一次船用总量。
	if group := result[fleetWarperItem]; group != nil && warpers > 0 {
		if group.sourceLimit > 0 {
			group.sourceLimit += warpers
		}
		if group.sinkLimit > 0 {
			group.sinkLimit += warpers
		}
	}
	return result
}

// transferRate 用本地可供、可收及合同上限的交集估算单个货种的实际周转量。
func (group *localCargoSlots) transferRate() float64 {
	var supply, demand float64
	for _, s := range group.sources {
		supply += s.rate
	}
	for _, d := range group.sinks {
		demand += d.rate
	}
	if group.sourceLimit > 0 {
		supply = min(supply, group.sourceLimit)
	}
	if group.sinkLimit > 0 {
		demand = min(demand, group.sinkLimit)
	}
	return min(supply, demand)
}

// localCargoBudget 对去回不重复计载；用供端及需端分别可证明的耗电上限中的较小者，覆盖本货种的任意孤立配对。
func localCargoBudget(req *Request, group *localCargoSlots, cargo, speed float64, sending map[int]bool, fleet map[int]float64) (rate, mw float64) {
	rate = group.transferRate()
	if rate <= 1e-8 {
		return 0, 0
	}
	group.active = true
	group.rate = rate
	for i := range group.sources {
		s := &group.sources[i]
		if s.rate > 0 {
			sending[s.tower] = true
		}
		for j := range group.sinks {
			d := &group.sinks[j]
			if s.tower == d.tower {
				continue
			}
			arc := ilsDroneArc(req.Objects[s.tower].First, req.Objects[d.tower].First)
			s.chargeArc, d.chargeArc = max(s.chargeArc, arc), max(d.chargeArc, arc)
			if s.rate <= 0 || d.rate <= 0 {
				continue
			}
			s.arc = max(s.arc, arc)
			d.arc = max(d.arc, arc)
			d.nearest = min(d.nearest, arc)
		}
	}
	endBudget := func(points, peers []localDroneEndpoint) float64 {
		sort.SliceStable(points, func(i, j int) bool { return points[i].arc > points[j].arc })
		var energy float64
		left := rate
		for i := range points {
			p := &points[i]
			if p.rate <= 0 {
				continue
			}
			// 额定制造流量受全星该货周转量限制，只参与单塔充电核验。
			p.chargeRate = min(p.chargeRate, rate)
			// InternalTickLocal 对一次往返扣除 800000 + 40000×单程弧长 J。
			energy += min(left, p.rate) / cargo * (.8 + .04*p.arc) / 60
			left -= min(left, p.rate)
			// CalcLocalSingleTripTime 每程包含巡航与两次起降。兼有供需的塔，其机器也可能去上游取货。
			p.load = localDispatchLoad(req, *p, peers, rate, cargo, speed)
			fleet[p.tower] += p.load
			req.Objects[p.tower].Building.Parameters[330] = 0
		}
		return energy
	}
	sourceMW, sinkMW := endBudget(group.sources, group.sinks), endBudget(group.sinks, group.sources)
	return rate, min(sourceMW, sinkMW)
}

// dispatchConflict 只保留本次真实混合派机失败时的分槽与总占机量，用于同星尝试移动补给点。
type dispatchConflict struct {
	slots map[int]*localCargoSlots
	fleet map[int]float64
}

// accountLocalFreight 完整核算当前塔位，不再试排其它位置。
func accountLocalFreight(req *Request, input ProductionRequest, actual *industryplan.PlanetActual) error {
	return measureLocalFreight(req, input, actual, nil)
}

// measureLocalFreight 为有带路和实体库存可对照的矿料、制造中间品及燃料计入持续用电，并说明其余未核验的本地货种。
func measureLocalFreight(req *Request, input ProductionRequest, actual *industryplan.PlanetActual, conflict *dispatchConflict) error {
	req.receiverDispatch = nil
	cargo, speed := input.Options.DroneCargo, input.Options.DroneSpeed
	var warpers float64
	for _, c := range input.Plan.OutboundFleet {
		warpers += c.WarperRatePerMinute
	}
	if cargo <= 0 || speed <= 0 {
		if input.Options.CompactMachineRows {
			slots := localFreightSlots(req, input.Plan, actual, cargo)
			for _, item := range slices.Sorted(maps.Keys(slots)) {
				group := slots[item]
				if len(group.sources) > 0 && len(group.sinks) > 0 {
					return &Error{PlanetID: req.PlanetID, Item: item, Code: "PLANET_LOCAL_FLEET", Message: "缺少无人机载量或速度，无法核验重排后的本地配送"}
				}
			}
		}
		for _, sink := range actual.InboundSinks {
			if sink.Relay {
				return &Error{PlanetID: req.PlanetID, Item: sink.ItemID, Code: "PLANET_LOCAL_FLEET", Message: "缺少无人机载量或速度，无法核验进口中转"}
			}
		}
		if warpers > 0 {
			return &Error{PlanetID: req.PlanetID, Item: fleetWarperItem, Code: "PLANET_LOCAL_FLEET", Message: "缺少无人机载量或速度，无法核验翘曲器本地配送"}
		}
		return nil
	}
	slots := localFreightSlots(req, input.Plan, actual, cargo)
	for _, sink := range actual.InboundSinks {
		if !sink.Relay {
			continue
		}
		group := slots[sink.ItemID]
		if group == nil || group.unknown || len(group.sinks) == 0 || !slices.ContainsFunc(group.sources, func(s localDroneEndpoint) bool {
			return s.tower == int(sink.BuildingIndex) && s.rate+fleetEpsilon >= sink.RatePerMinute
		}) {
			return &Error{PlanetID: req.PlanetID, Item: sink.ItemID, Code: "PLANET_LOCAL_FLEET", Message: fmt.Sprintf("无法核验 %d 号进口中转塔的本地供给与接货机位", sink.BuildingIndex)}
		}
	}
	if warpers > 0 {
		group := slots[fleetWarperItem]
		if group == nil || group.unknown || group.transferRate()+fleetEpsilon < warpers {
			return &Error{PlanetID: req.PlanetID, Item: fleetWarperItem, Code: "PLANET_LOCAL_FLEET", Message: "无法从本星翘曲器供需槽核对全部派船补给量"}
		}
	}
	sending, fleet := map[int]bool{}, map[int]float64{}
	var details, unknown []string
	freight := []quant.ItemRate{}
	var power float64
	catalog, _ := facts.Load()
	for _, item := range slices.Sorted(maps.Keys(slots)) {
		group := slots[item]
		if len(group.sources) == 0 || len(group.sinks) == 0 {
			continue
		}
		name := fmt.Sprint(item)
		if catalog != nil {
			if f, ok := catalog.Lookup(item); ok {
				name = f.Name
			}
		}
		if group.unknown {
			if input.Options.CompactMachineRows {
				return &Error{PlanetID: req.PlanetID, Item: item, Code: "PLANET_LOCAL_FLEET", Message: "重排后的本地货槽缺少实物流量或派机凭证，无法核验持续用电"}
			}
			unknown = append(unknown, name)
			continue
		}
		rate, mw := localCargoBudget(req, group, float64(cargo), speed, sending, fleet)
		if rate > 0 {
			if need, available := hardLocalFleetFloor(group, float64(cargo), speed); need > float64(available)+1e-7 {
				return localFleetFailure(req.PlanetID, item, int(math.Ceil(need)), available, fmt.Sprintf("%s的实际带口每分钟必须接货。即使全部满载并走最近塔对，至少需要 %g 架无人机，所有可派机的现有供需塔合计只有 %d 个机位，需分散工序或增设接驳塔。", name, need, available))
			}
			power += mw
			freight = append(freight, quant.ItemRate{ItemID: item, RatePerMinute: rate})
			details = append(details, fmt.Sprintf("%s %g 件/分", name, rate))
		}
	}
	req.dronePowerMW = power
	if power > 0 {
		maxFleet := func(active map[int]bool) int {
			maxDrones := 0
			for tower := range active {
				maxDrones = max(maxDrones, int(math.Ceil(fleet[tower]))+1)
			}
			return maxDrones
		}
		maxDrones := maxFleet(sending)
		mixedFleet := false
		direction := "请给上述货种的本地供货塔配机，每座按最长往返计最多准备 %d 架；纯收货塔留空。"
		if maxDrones > 100 {
			picking := map[int]bool{}
			for _, group := range slots {
				if !group.active {
					continue
				}
				for _, d := range group.sinks {
					if d.rate > 0 && fleet[d.tower] > 0 {
						picking[d.tower] = true
					}
				}
			}
			if pickupMax := maxFleet(picking); pickupMax > 0 && pickupMax < maxDrones {
				sending, maxDrones = picking, pickupMax
				direction = "请给上述货种的本地收货塔配机取货，每座按最长往返计最多准备 %d 架；纯供货塔留空。"
			}
			if maxDrones > 100 {
				if mixed := mixedLocalDispatch(slots, fleet); mixed != nil {
					mixedFleet = true
					sending, maxDrones = mixed, maxFleet(mixed)
					direction = "请只给本图最低起运量为 100%% 的本地塔装机，每座最多 %d 架；同星各货种分别由供货塔送或收货塔取，其余参与塔的起运量已设为 10%%，请留空机位。"
				}
			}
		}
		if maxDrones > 100 {
			if conflict != nil {
				conflict.slots, conflict.fleet = slots, fleet
			}
			// 只调整确实阻塞混合派机的货物。单侧最忙的塔未必是瓶颈，对端可能完全能取走它的货。
			item, tower, required := blockedLocalCargo(slots, fleet)
			if tower < 0 {
				return &Error{PlanetID: req.PlanetID, Code: "PLANET_LOCAL_FLEET", Message: "本地配送机位与实际收发塔不一致，无法确认派机能力"}
			}
			failure := localFleetShortfall(req, item, tower, required, slots)
			if input.Plan.MaterialQuote() {
				failure.DownstreamItemID = sharedReceiverOutput(req, failure, tower, slots, fleet)
			}
			if s := input.Options.subdivision; s != nil && s.quotedParts != nil {
				s.quotedParts.observe(req, tower, failure, slots)
				if input.Plan.MaterialQuote() {
					failure.SharedFactoryBlock = s.quotedParts.sharedFactoryBlock(req, input.Plan, failure, slots, fleet)
				}
			}
			return failure
		}
		// 改由另一端派机后，旧方向不能继续标为满载派机。机位、充电和蓝图必须采用同一份派机表。
		for tower := range fleet {
			b := &req.Objects[tower].Building
			b.Parameters[326] = 10
			if sending[tower] {
				b.Parameters[326] = 100
			}
		}
		drones := map[int]int{}
		for tower := range sending {
			count := maxDrones
			if mixedFleet {
				count = int(math.Ceil(fleet[tower])) + 1
			}
			drones[tower] = count
		}
		if input.Options.PlanetaryReceivers {
			req.receiverDispatch = drones
		}
		if req.intakeDrones != nil {
			req.intakeDrones = drones
		}
		reserveMineCharging(req, input.Plan, slots)
		// 普通工区和紧凑工区都可能共塔。保留原图和回退时也须按同一批实接带口留电。
		reserveSharedFactoryCharging(req, slots, actual.Fleet)
		req.droneChargingMW = droneStationCharging(slots, drones, float64(cargo), speed, power)
		actual.Warnings = append(actual.Warnings, fmt.Sprintf("本地无人机持续用电已预留 %.3f MW（%s）。每架满载 %d 件。%s配对塔均关闭无人机自动补充。须与原有同货种物流隔离，开工先备货和充电。", power, strings.Join(details, "、"), cargo, fmt.Sprintf(direction, maxDrones)))
		if mixedFleet {
			var locations []string
			for _, i := range slices.Sorted(maps.Keys(sending)) {
				obj := req.Objects[i]
				locations = append(locations, fmt.Sprintf("%d 号塔（经度 %.2f°、纬度 %.2f°）%d 架", obj.Building.Index, math.Remainder(obj.First.Longitude, 2*math.Pi)*180/math.Pi, obj.First.Latitude*180/math.Pi, int(math.Ceil(fleet[i]))+1))
			}
			actual.Warnings = append(actual.Warnings, "本星手动装入无人机的塔和数量为"+strings.Join(locations, "，")+"。其余对应塔留空机位。")
		}
	}
	if len(unknown) > 0 {
		actual.Warnings = append(actual.Warnings, fmt.Sprintf("以下货物还有本地供需塔，尚无法从现有蓝图带路定出配送电耗：%s。开工时须核对实际配对、配机和持续供电。", strings.Join(unknown, "、")))
	}
	actual.LocalFreight = freight
	return nil
}

// sharedReceiverOutput 仅在本供与取货两端整塔都超限、主货独占本供塔却足够时，检查对端共塔出料。
// 只看这次实摆的最忙需塔，不与中继或分塔重试的带口拼接。
func sharedReceiverOutput(req *Request, failure *industryplan.LocalFleetError, source int, slots map[int]*localCargoSlots, fleet map[int]float64) int {
	limit := float64(failure.Capacity - 1)
	if failure.PeakInput != 0 || failure.PeakOutput <= 0 || failure.PeakLoad <= 0 || failure.PeakLoad > limit {
		return 0
	}
	receiver, load := localDronePeak(slots[failure.ItemID].sinks, fleet)
	if receiver < 0 || receiver == source || load <= limit {
		return 0
	}
	other := localFleetShortfall(req, failure.ItemID, receiver, int(math.Ceil(load))+1, slots)
	return other.SharedOutputItem()
}

// localFleetShortfall 核算一座实摆塔的全部占机量。其他货物只有单独派机也两端超额时才记入 OtherLoads。
func localFleetShortfall(req *Request, item, tower, required int, slots map[int]*localCargoSlots) *industryplan.LocalFleetError {
	var peakOutput, peakInput, peakLoad, relayLoad float64
	var relayItem int
	var contributors []string
	var other []industryplan.LocalFleetLoad
	var flows []industryplan.LocalFleetFlow
	for _, id := range slices.Sorted(maps.Keys(slots)) {
		g := slots[id]
		if !g.active {
			continue
		}
		load := 0.0
		var peaks, rates [2]float64
		for i, side := range [][]localDroneEndpoint{g.sources, g.sinks} {
			for _, p := range side {
				peaks[i] = max(peaks[i], p.load)
				if p.tower == tower && p.load > 0 {
					load += p.load
					rates[i] += min(g.rate, p.rate)
					rate := min(g.rate, p.rate)
					if i == 1 {
						rate = -rate
					}
					flows = append(flows, industryplan.LocalFleetFlow{ItemID: id, Rate: rate, Load: p.load})
					contributors = append(contributors, fmt.Sprintf("%d %s %g 件/分 × %g 架时/时", id, []string{"本供", "本需"}[i], min(g.rate, p.rate), p.load))
				}
			}
		}
		// 另一货种即使独占各自的塔，送货和取货仍分别有塔放不下，才合并反馈。
		if needed := int(math.Ceil(min(peaks[0], peaks[1]))) + 1; needed > 100 {
			other = append(other, industryplan.LocalFleetLoad{ItemID: id, Required: needed})
		}
		// 阻塞货物可能只是和大流量中继共塔。优先把占机最多的中继分离，无需迁移这条生产线。
		if load > relayLoad && rates[1] > 0 && isLocalRelay(&req.Objects[tower].Building, id) {
			relayItem, relayLoad = id, load
		}
		if id == item {
			peakLoad = load
			peakOutput, peakInput = rates[0], rates[1]
		}
	}
	failure := localFleetFailure(req.PlanetID, item, required, 100, fmt.Sprintf("本地配送未找到可核验的派机方案：塔号 %d 按实际距离需预留 %d 架，原版只有 100 个机位（%s）。需缩短塔对距离、分塔或分散工序后再生成。", req.Objects[tower].Building.Index, required, strings.Join(contributors, "、")))
	failure.PeakInput, failure.PeakOutput, failure.PeakLoad = peakInput, peakOutput, peakLoad
	failure.RelayItem = relayItem
	if relayItem == 0 {
		failure.TowerFlows, failure.FixedLoad = towerPortLoads(req, tower, flows)
	}
	failure.OtherLoads = slices.DeleteFunc(other, func(load industryplan.LocalFleetLoad) bool { return load.ItemID == item })
	return failure
}

// towerPortLoads 职责：将超限塔的实物带口和独立补给分别对应到实际占机量。
// 使用：为共塔制造块试拆提供证据。边界：不拆分混用同一货槽的负荷，不拿部分周转量推断制造规模。
func towerPortLoads(req *Request, tower int, flows []industryplan.LocalFleetFlow) ([]industryplan.LocalFleetFlow, float64) {
	var belts []industryplan.LocalFleetFlow
	var fixed float64
	for _, flow := range flows {
		var rate, auxiliary float64
		for _, port := range req.localPorts {
			if port.BuildingIndex != tower || port.ItemID != flow.ItemID ||
				(port.Kind == "external-input" || port.Kind == warperDemand) != (flow.Rate < 0) {
				continue
			}
			if port.Kind == warperFeed || port.Kind == warperDemand {
				auxiliary += port.RatePerMinute
			} else {
				rate += port.RatePerMinute
			}
		}
		expected := math.Abs(flow.Rate)
		switch {
		case rate > 0 && auxiliary == 0 && math.Abs(rate-expected) <= quant.FlowTolerance(rate, expected):
			belts = append(belts, flow)
		case auxiliary > 0 && rate == 0 && math.Abs(auxiliary-expected) <= quant.FlowTolerance(auxiliary, expected):
			fixed += flow.Load
		default:
			return nil, 0
		}
	}
	return belts, fixed
}

// localFleetFailure 将派机证据反馈给分工器，保留原来的星球和物品诊断。
func localFleetFailure(planetID int64, item, required, capacity int, message string) *industryplan.LocalFleetError {
	return &industryplan.LocalFleetError{ItemID: item, Required: required, Capacity: capacity, Err: &Error{PlanetID: planetID, Item: item, Code: "PLANET_LOCAL_FLEET", Message: message}}
}

// ilsDroneArc 与原版用两停机坪平均半径乘圆心角一致。型号 50 地表原点半径 200.2 m，停机坪沿径向高 26 m。
func ilsDroneArc(a, b Position) float64 {
	cos := math.Sin(a.Latitude)*math.Sin(b.Latitude) + math.Cos(a.Latitude)*math.Cos(b.Latitude)*math.Cos(a.Longitude-b.Longitude)
	return 226.2 * math.Acos(max(-1, min(1, cos)))
}
