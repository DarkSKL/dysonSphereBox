package planet

// 文件职责：把独立来源集中发运时的剩余整船需求落实到真实收货槽。
// 使用：仅为首次逐塔分配后仍有缺口的货物施工。边界：既有进料带、交付和仓储的额定合同不变。

import (
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/transport"
	"context"
	"fmt"
	"math"
)

// reserveArrivalSlots 优先开通现有进料槽，再考虑可转发的空槽，最后才建新塔。
// 额外转运的每分钟件数随实装槽写入派机核算。不能用没有本地去向的空仓充当生产进料。
func reserveArrivalSlots(ctx context.Context, req *Request, input ProductionRequest, catalog *placement.Catalog, proof *industryplan.PlanetActual, relay *fleetDispatch, towers []int, belts map[fleetFeed]float64, capacity int) error {
	if len(input.Options.ArrivalRates) == 0 {
		return nil
	}
	var sites stationSites
	for _, c := range input.Plan.Inbound {
		item := c.ItemID
		rates := input.Options.ArrivalRates[item]
		if len(rates) == 0 {
			continue
		}
		take, peers := inboundDestinations(req, input.Plan, c, towers, belts)
		// 同星可能既向外出售本地产品，又接收另一星的同货余料。额外仓不能反过来
		// 充当出口中继的本供，分仓的进口须留在专用库存中。
		storage := req.pureReceiving(c)
		if take && req.receivingImports == nil {
			for _, port := range input.Plan.Ports {
				if port.ItemID == item && port.Kind == "storage" && port.StorageItems > 0 && port.RatePerMinute+1e-8 >= c.RatePerMinute {
					storage = true
					peers = nil
					break
				}
			}
		}
		var active, available []int
		for _, i := range towers {
			b := &req.Objects[i].Building
			if s := stationSlot(b, item); s >= 0 {
				p := b.Parameters[s*6:]
				if !storage && p[1] == 2 && p[3] > 0 && req.directImports[fleetFeed{int32(i), item}] == 0 {
					r := belts[fleetFeed{b.Index, item}]
					if r > 0 && p[2] == 0 && !relay.excluded[fleetFeed{int32(i), item}] && int(p[3]) >= capacity {
						active = append(active, i)
					}
				}
				continue
			}
			if input.Options.IsolateInbound {
				continue
			}
			free := stationSlot(b, 0) >= 0
			for j := range 5 {
				v := b.Parameters[j*6:]
				if v[0] != 0 && v[2] != 0 {
					free = false
					break
				}
			}
			if free {
				available = append(available, i)
			}
		}
		if len(peers) == 0 && !take {
			return fmt.Errorf("星球 %d 物品 %d 的额外收货槽没有可核实的进料带、中转去向或领取口", req.PlanetID, item)
		}
		for rank, rate := range rates {
			if err := ctx.Err(); err != nil {
				return err
			}
			if !(rate > 0 && rate <= c.RatePerMinute+1e-7) {
				return fmt.Errorf("星球 %d 额外收货分流速率无效", req.PlanetID)
			}
			i, n := -1, -1
			isRelay := len(peers) > 0
			for _, idx := range active {
				b := &req.Objects[idx].Building
				slot := stationSlot(b, item)
				if b.Parameters[slot*6+2] == 0 && belts[fleetFeed{b.Index, item}] >= rate {
					i, n, isRelay = idx, slot, false
					b.Parameters[slot*6+2] = 2
					break
				}
			}
			if i < 0 {
				local := 0
				if isRelay {
					if relay.droneCargo <= 0 || relay.droneSpeed <= 0 {
						return fmt.Errorf("星球 %d 的额外收货需要本地配送科技", req.PlanetID)
					}
					if relay.relaySources == nil {
						relay.collectRelaySources(input)
					}
					relay.relaySources[item] = peers
					local = 1
				}
				relay.rates[item] = rate
				i, n = inboundFreeSlot(relay, available, item, peers)
				if i < 0 {
					if limit := input.Options.MiningStationLimit; limit > 0 && len(towers) >= limit {
						return &Error{PlanetID: req.PlanetID, Item: item, Code: "PLANET_FLEET_SITE", Message: "集中发货所需收货塔超过可用上限"}
					}
					var preferred *fleetDispatch
					if isRelay {
						// 退件后的独立中继优先照顾已接近上限的带口，逐塔扣除前面装入的真实流量。
						if input.Options.IsolateInbound {
							relay.rankIsolatedInbound(ctx, input, *proof, c, 1, nil)
						}
						preferred = relay
					}
					pos, ok := sites.take(ctx, req, catalog, preferred, item)
					if !ok {
						if err := ctx.Err(); err != nil {
							return err
						}
						return &Error{PlanetID: req.PlanetID, Item: item, Code: "PLANET_FLEET_SITE", Message: "无法为集中到货找到足够塔位"}
					}
					i, n = len(req.Objects), 0
					req.Objects = append(req.Objects, stationObject(nextObjectIndex(req.Objects), pos, item, local, 2, false))
					towers = append(towers, i)
					if isRelay {
						req.Objects[i].Module = isolatedInboundModule
					}
				} else {
					v := req.Objects[i].Building.Parameters[n*6:]
					v[0], v[1], v[2], v[3] = int32(item), int32(local), 2, int32(capacity)
				}
				if isRelay {
					relay.reserveRelay(i, item)
				}
			}
			o := req.Objects[i]
			batches := transport.SlotBatches(min(capacity, int(o.Building.Parameters[n*6+3])), c.Cargo)
			proof.InboundCapacity[item] += batches
			proof.InboundSinks = append(proof.InboundSinks, industryplan.InboundSink{
				Reserve: rank + 1, BuildingIndex: int32(i), ItemID: item, RatePerMinute: rate, Batches: batches, Relay: isRelay,
				Longitude: math.Remainder(o.First.Longitude, 2*math.Pi) * 180 / math.Pi, Latitude: o.First.Latitude * 180 / math.Pi,
			})
		}
	}
	return nil
}
