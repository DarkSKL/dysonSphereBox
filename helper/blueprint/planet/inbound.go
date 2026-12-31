package planet

// 文件职责：按整星实际远需货槽核算在途预订，补足带路供料和直接交付。使用：配船后、本地机位和供电终检前。
// 边界：不改动已有货物和相反的远供角色，不以本地余量冲抵进口，不缩小原有物料合同。

import (
	"context"
	"fmt"
	"math"

	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/transport"
)

// pureReceiving 职责：识别全部进口都已由直通仓签收的物品。使用：普通补槽、额外整船和补足合同站数。
// 边界：比较真实剩余进口，不把本地产量、同货外供、出口或带口的额定速率当作直通流量。
func (req *Request) pureReceiving(c industryplan.InboundCargo) bool {
	rate := req.receivingImports[c.ItemID]
	return rate > 0 && math.Abs(rate-c.RatePerMinute) <= 1e-8
}

// inboundDestinations 职责：核实同货可领取的独立仓和本地中转去向；使用：普通预订与追加整船共用；边界：只有本需标记的空仓不能证明存在用料，混合交付只认已登记的专用份额。
func inboundDestinations(req *Request, plan industryplan.PlanetPlan, c industryplan.InboundCargo, towers []int, belts map[fleetFeed]float64) (bool, []localDroneEndpoint) {
	if req.pureReceiving(c) {
		return true, nil
	}
	var take, export, manual, stored float64
	for _, p := range plan.Ports {
		if p.ItemID != c.ItemID || !(p.RatePerMinute > 0) {
			continue
		}
		switch p.Kind {
		case "delivery":
			take += p.RatePerMinute
		case "storage":
			stored += p.RatePerMinute
		case "export":
			export += p.RatePerMinute
		case "external-export":
			manual += p.RatePerMinute
		}
	}
	// 物料报价尚未绑定全部交付槽，沿用原来按整星端口判断的口径。
	quoted := plan.MaterialQuote()
	if quoted || req.receivingImports == nil {
		take += stored
	}
	canDeliver := take > 0 && (quoted || req.receivingImports == nil && take+1e-8 >= c.RatePerMinute)
	// 独立交付已由 directImports 逐槽绑定，不能再次拿这部分需求为普通空仓授权。
	for key, rate := range req.directImports {
		if !quoted && key.item == c.ItemID && rate > 0 {
			take = 0
			canDeliver = false
			break
		}
	}
	var peers []localDroneEndpoint
	for _, i := range towers {
		b := &req.Objects[i].Building
		n := stationSlot(b, c.ItemID)
		if n < 0 || req.directImports[fleetFeed{int32(i), c.ItemID}] > 0 {
			continue
		}
		p := b.Parameters[n*6:]
		if p[1] != 2 || p[3] <= 0 {
			continue
		}
		rate := belts[fleetFeed{b.Index, c.ItemID}]
		if rate <= 0 {
			// 中转出口和领取口不一定接带。必须有对应的实物角色和同货合同。
			switch {
			case quoted:
				rate = c.RatePerMinute
			case p[2] == 1:
				rate = export
			case p[2] == 0 && (req.receivingImports == nil || req.Objects[i].Module == "物料中转"):
				rate = manual + take
			}
		}
		if rate > 0 {
			peers = append(peers, localDroneEndpoint{tower: i, rate: rate})
		}
	}
	return canDeliver, peers
}

// reserveInbound 职责：逐货种准备实际远需槽。使用：制造、能源、交付和发货塔全部就位后。
// 边界：无在途合同的单星接口保留原行为，取消或缺塔时不写通过凭证。
// 逻辑流：1. 核对整船槽容和带路上限 => 2. 优先开放已有直连进料槽 => 3. 就近分流至空槽或新塔 => 4. 回传实物容量。
func reserveInbound(ctx context.Context, req *Request, input ProductionRequest, catalog *placement.Catalog, actual ...*industryplan.PlanetActual) error {
	if len(input.Plan.Inbound) == 0 {
		return nil
	}
	capacity, err := transport.StationItemCapacity(2104)
	if err != nil {
		return err
	}
	var towers []int
	for i, o := range req.Objects {
		if o.Building.ItemID == 2104 && len(o.Building.Parameters) == 2048 {
			towers = append(towers, i)
		}
	}
	belts := make(map[fleetFeed]float64)
	for _, p := range req.localPorts {
		if p.Kind == "external-input" {
			belts[fleetFeed{int32(p.BuildingIndex), p.ItemID}] += p.RatePerMinute
		}
	}
	proof := industryplan.PlanetActual{InboundCapacity: make(map[int]int, len(input.Plan.Inbound))}
	// 整星预订成功后再关闭没有去向的远需，失败时保留原槽供上层重试。
	var unused [][]int32
	relay := fleetDispatch{req: req, rates: map[int]float64{}, droneCargo: float64(input.Options.DroneCargo), droneSpeed: input.Options.DroneSpeed}
	var sites stationSites
	// 指定站对同时开放双向运输。配船已确定，这些塔不能再作为反向无合同货物的进口备选。
	for _, pair := range input.Options.SeparateExportPairs {
		if pair[1] >= 0 {
			continue
		}
		for _, a := range actual {
			for _, station := range a.Fleet {
				for _, cargo := range station.Cargo {
					if cargo.ItemID == pair[0] && cargo.VesselLoad > 0 {
						if relay.excluded == nil {
							relay.excluded = map[fleetFeed]bool{}
						}
						relay.excluded[fleetFeed{station.BuildingIndex, -pair[1]}] = true
					}
				}
			}
		}
	}
	for _, c := range input.Plan.Inbound {
		if err := ctx.Err(); err != nil {
			return err
		}
		item := c.ItemID
		perSlot := transport.SlotBatches(capacity, c.Cargo)
		if perSlot == 0 || c.Batches <= 0 || !(c.RatePerMinute > 0) {
			return &Error{PlanetID: req.PlanetID, Item: item, Code: "PLANET_FLEET_ROUTE", Message: "无法在星际收货槽中预留完整船次"}
		}
		var alternatives []int
		canDeliver, peers := inboundDestinations(req, input.Plan, c, towers, belts)
		pure := req.pureReceiving(c)
		firstSink := len(proof.InboundSinks)
		unrated := false
		var direct float64
		add := func(i, n int, rate float64, isRelay bool) {
			o := req.Objects[i]
			batches := transport.SlotBatches(min(capacity, int(o.Building.Parameters[n*6+3])), c.Cargo)
			proof.InboundCapacity[item] += batches
			if rate > 0 && batches > 0 {
				proof.InboundSinks = append(proof.InboundSinks, industryplan.InboundSink{
					Direct:        req.directImports[fleetFeed{int32(i), item}] > 0,
					BuildingIndex: int32(i), ItemID: item, RatePerMinute: rate, Batches: batches, Relay: isRelay,
					Longitude: math.Remainder(o.First.Longitude, 2*math.Pi) * 180 / math.Pi, Latitude: o.First.Latitude * 180 / math.Pi,
				})
			}
		}
		for _, i := range towers {
			b := &req.Objects[i].Building
			n := stationSlot(b, item)
			if n < 0 {
				continue
			}
			p := b.Parameters[n*6:]
			rate := belts[fleetFeed{b.Index, item}]
			assigned := req.directImports[fleetFeed{int32(i), item}]
			if pure && (p[1] != 0 || rate > 0) {
				// 原料可能由本地货源供给同货带口，或本地溢出仓正在接料。都不能占用这份星际订单。
				if p[2] == 2 {
					unused = append(unused, p)
				}
				continue
			}
			// 普通空仓既不计在途容量，也不允许在分图回读时以无限速率进入配对。
			// 本供远需必须能把同货送到另一座本需塔。物料报价阶段尚未绑定全部实体。
			if p[2] == 2 && !input.Plan.MaterialQuote() && !(assigned > 0 || rate > 0) &&
				!canDeliver && !(p[1] == 1 && len(peers) > 0) {
				unused = append(unused, p)
				continue
			}
			excluded := relay.excluded[fleetFeed{int32(i), item}]
			if excluded && p[2] == 2 {
				// 只转交真实本需进料，不动直接交付、仓储或本供中转。保留原消耗口，按完整合同重新分配进口。
				if p[1] != 2 || rate <= 0 || assigned > 0 {
					return &Error{PlanetID: req.PlanetID, Item: item, Code: "PLANET_FLEET_ROUTE", Message: "发货塔上的反向进口不能转为本地进料"}
				}
				p[2] = 0
			}
			if p[1] == 2 && p[2] == 0 && !excluded && assigned == 0 && rate > 0 && transport.SlotBatches(int(p[3]), c.Cargo) > 0 {
				alternatives = append(alternatives, i)
			}
			if p[2] == 2 {
				if assigned > 0 {
					rate = assigned
					direct += assigned
				}
				unrated = unrated || rate <= 0 && transport.SlotBatches(int(p[3]), c.Cargo) > 0
				add(i, n, rate, false)
			}
		}
		if want := req.receivingImports[item]; want > 0 && !pure && math.Abs(direct-want) > 1e-8 {
			return &Error{PlanetID: req.PlanetID, Item: item, Code: "PLANET_FLEET_ROUTE", Message: "独立交付仓实装速率与未被工序占用的进口份额不符"}
		}
		if direct > 0 && unrated {
			return &Error{PlanetID: req.PlanetID, Item: item, Code: "PLANET_FLEET_ROUTE", Message: "混合交付存在未经核定收货速率的远需槽"}
		}
		for _, i := range alternatives {
			if c.MissingBatches(proof) == 0 {
				break
			}
			b := &req.Objects[i].Building
			n := stationSlot(b, item)
			b.Parameters[n*6+2] = 2
			add(i, n, belts[fleetFeed{b.Index, item}], false)
		}
		missing := c.MissingBatches(proof)
		if missing == 0 && direct == 0 {
			continue
		}
		// 直接交付和仓储开放额外远需槽。带路消耗及中转必须由本供塔将来料送到已有本需槽。
		local := 0
		if missing > 0 && len(peers) > 0 {
			local = 1
			if relay.relaySources == nil {
				if relay.droneCargo > 0 && relay.droneSpeed > 0 {
					relay.collectRelaySources(input)
				} else {
					relay.relaySources = make(map[int][]localDroneEndpoint)
				}
			}
			// 每条航线分给此槽的份额至多为单槽整船数 / 全部在途船次。逐塔表也按同一速率验收，
			// 即使以后改走短线，原中转塔也不能承担超过本次派机核算的上限。
			relay.relaySources[item] = peers
			relay.rates[item] = c.RatePerMinute * min(1, float64(perSlot)/float64(c.Batches))
			// 每座已接带的收货塔先用自己的在途额度，剩下的进口才需要本地转送。
			// 同星另有生产或开采时，本供货物依然独立计入本地派机和供电。
			if !unrated {
				left := c.RatePerMinute
				for _, sink := range proof.InboundSinks[firstSink:] {
					left -= min(sink.RatePerMinute, c.RatePerMinute*(float64(sink.Batches)/float64(c.Batches)))
				}
				count := 1 + (missing-1)/perSlot
				if left > 0 {
					relay.rates[item] = min(relay.rates[item], left/float64(count))
				}
			}
		} else if missing > 0 {
			if !canDeliver || direct > 0 {
				return &Error{PlanetID: req.PlanetID, Item: item, Code: "PLANET_FLEET_ROUTE", Message: "新增远需槽找不到可接货的本需塔或交付仓"}
			}
		}
		// 仅对实物重排的带口中继另选独立塔。直交、仓储及已有直连槽仍沿用原速率和整船预订。
		isolate := local == 1 && input.Options.IsolateInbound && !input.Plan.MaterialQuote()
		if isolate {
			count := 1 + (missing-1)/perSlot
			if limit := input.Options.MiningStationLimit; limit > 0 && len(towers)+count > limit {
				return &Error{PlanetID: req.PlanetID, Item: item, Code: "PLANET_FLEET_SITE", Message: fmt.Sprintf("独立进口中继需 %d 座星际物流站，超过 %d 座上限", len(towers)+count, limit)}
			}
			if relay.droneCargo <= 0 || relay.droneSpeed <= 0 {
				return &Error{PlanetID: req.PlanetID, Item: item, Code: "PLANET_LOCAL_FLEET", Message: "缺少无人机载量或速度，无法核验独立进口中继"}
			}
			relay.rankIsolatedInbound(ctx, input, proof, c, count, actual)
		}
		for ; missing > 0; missing -= perSlot {
			if err := ctx.Err(); err != nil {
				return err
			}
			i, n := -1, -1
			if !isolate {
				i, n = inboundFreeSlot(&relay, towers, item, peers)
			}
			if i < 0 {
				if limit := input.Options.MiningStationLimit; limit > 0 && len(towers) >= limit {
					return &Error{PlanetID: req.PlanetID, Item: item, Code: "PLANET_FLEET_SITE", Message: fmt.Sprintf("现有 %d 座星际物流站没有可用收货槽，增塔将超过 %d 座上限", len(towers), limit)}
				}
				pos, ok := sites.take(ctx, req, catalog, &relay, item)
				if !ok {
					if err := ctx.Err(); err != nil {
						return err
					}
					return &Error{PlanetID: req.PlanetID, Item: item, Code: "PLANET_FLEET_SITE", Message: fmt.Sprintf("按去程预订还差 %d 船，找不到满足间距的星际收货塔位置", missing)}
				}
				i = len(req.Objects)
				n = 0
				req.Objects = append(req.Objects, stationObject(nextObjectIndex(req.Objects), pos, item, local, 2, false))
				if isolate {
					req.Objects[i].Module = isolatedInboundModule
				}
				towers = append(towers, i)
			} else {
				p := req.Objects[i].Building.Parameters[n*6:]
				p[0], p[1], p[2], p[3] = int32(item), int32(local), 2, int32(capacity)
			}
			if local == 1 && relay.droneCargo > 0 && relay.droneSpeed > 0 {
				relay.reserveRelay(i, item)
			}
			add(i, n, relay.rates[item], local == 1)
		}
		if direct > 0 || !unrated && local == 1 {
			if err := req.balanceMixedImports(c, direct, proof.InboundSinks[firstSink:]); err != nil {
				return err
			}
		}
	}
	if len(actual) > 0 && actual[0] != nil {
		// 补塔排序也需看已配货船和共用塔的真实负荷，不能把带口周围视为空闲。
		proof.Fleet, proof.Ports = actual[0].Fleet, actual[0].Ports
	}
	if err := reserveArrivalSlots(ctx, req, input, catalog, &proof, &relay, towers, belts, capacity); err != nil {
		return err
	}
	for _, p := range unused {
		p[2] = 0
	}
	for _, a := range actual {
		a.InboundCapacity, a.InboundSinks = proof.InboundCapacity, proof.InboundSinks
	}
	return nil
}

// balanceMixedImports 职责：独立交付与生产各自分配原进口份额。使用：同货混合用途的直连和中转落位后。
// 边界：不能用交付槽替代进料。各槽上限之和等于整星合同，逐塔配对即使归一化也不能在两用途间转移。
func (req *Request) balanceMixedImports(c industryplan.InboundCargo, direct float64, sinks []industryplan.InboundSink) error {
	remaining := c.RatePerMinute - direct
	var belts, relays float64
	for i := range sinks {
		s := &sinks[i]
		if req.directImports[fleetFeed{s.BuildingIndex, c.ItemID}] > 0 {
			continue
		}
		s.RatePerMinute = min(s.RatePerMinute, c.RatePerMinute*(float64(s.Batches)/float64(c.Batches)))
		if s.Relay {
			relays += s.RatePerMinute
		} else {
			belts += s.RatePerMinute
		}
	}
	available := belts + relays
	if available <= 0 || remaining <= 0 || available+1e-8 < remaining {
		return &Error{PlanetID: req.PlanetID, Item: c.ItemID, Code: "PLANET_FLEET_ROUTE", Message: fmt.Sprintf("独立交付预留 %.6g 件/分钟后，生产需接收 %.6g 件/分钟，实际可用 %.6g", direct, remaining, available)}
	}
	// 先用直连制造塔。只有直连带路或在途仓容不足时才需要无人机搬运剩余部分。
	for i := range sinks {
		s := &sinks[i]
		if s.Relay {
			s.RatePerMinute *= min(1, max(0, remaining-belts)/relays)
		} else if req.directImports[fleetFeed{s.BuildingIndex, c.ItemID}] == 0 {
			s.RatePerMinute *= min(1, remaining/belts)
		}
	}
	return nil
}

// inboundFreeSlot 职责：在能共用的远需空槽中优先缩短最远派机距离。使用：在途缺口分流。
// 边界：本地塔可自由配对，收货塔扎堆时也要覆盖最远带口。整星仍逐塔复核机位和供电。
func inboundFreeSlot(a *fleetDispatch, towers []int, item int, peers []localDroneEndpoint) (int, int) {
	best, slot := -1, -1
	longest, cost := math.Inf(1), math.Inf(1)
	for _, i := range towers {
		o := a.req.Objects[i]
		if a.excluded[fleetFeed{int32(i), item}] {
			continue
		}
		n := stationSlot(&o.Building, 0)
		if n < 0 || stationSlot(&o.Building, item) >= 0 {
			continue
		}
		if len(peers) == 0 {
			return i, n
		}
		if a.droneCargo > 0 && a.droneSpeed > 0 && !a.canReuseRelaySlot(i, item) {
			continue
		}
		var far, distance float64
		for _, p := range peers {
			arc := ilsDroneArc(o.First, a.req.Objects[p.tower].First)
			far = max(far, arc)
			distance += min(p.rate, a.rates[item]) * arc
		}
		if far < longest || far == longest && distance < cost {
			best, slot, longest, cost = i, n, far, distance
		}
	}
	return best, slot
}
