package planet

// 文件职责：为实测共塔机位超限后的进口中继另选位置。使用：仅在真实重新派单且直连槽仍有缺口时。
// 边界：试算只决定选址顺序。原始进口、整船额度、直发与补给均由原配船流程重新核对。

import (
	"cmp"
	"context"
	"maps"
	"math"
	"slices"

	"DysonSphereBox/helper/industryplan"
)

// isolatedInboundModule 标记仅服务一项进口的新增塔。选择本星翘曲器接带点时应保留它的本地机位。
const isolatedInboundModule = "独立进口中继"

// inboundLeg 记录实际本地端口的流量上界和往返分钟数，按最远一程优先分配。
type inboundLeg struct {
	rate, trip float64
}

// inboundLoad 估算一座塔在多对端条件下的派机占用。使用：按现有端口上限分摊同一份流量。
// 边界：legs 已按航时从长到短排列。多个新中继的合计份额按最远新塔估计，不给每座重复整星货量。
func inboundLoad(legs []inboundLeg, extra inboundLeg, limit, cargo float64) float64 {
	var load float64
	for _, leg := range legs {
		if extra.rate > 0 && extra.trip >= leg.trip {
			take := min(limit, extra.rate)
			load += take * extra.trip
			limit -= take
			extra.rate = 0
		}
		take := min(limit, leg.rate)
		load += take * leg.trip
		limit -= take
		if limit <= 0 {
			break
		}
	}
	return (load + min(limit, extra.rate)*extra.trip) / cargo
}

// inboundRecipient 保留本地实际消耗口、同塔其它货物的共享机位及同货的其余供给端。
type inboundRecipient struct {
	position     Position
	rate, shared float64
	sources      []inboundLeg
}

// inboundRecipients 按当前船单、真实本地槽和前序已分配的进口恢复同塔负荷。
// 边界：补给塔此时尚未选定，按逐塔实配船时的翘曲器用量和最远航程预留，终检仍按实际补给位置复算。
func (a *fleetDispatch) inboundRecipients(input ProductionRequest, actual industryplan.PlanetActual, item int) []inboundRecipient {
	slots := localFreightSlots(a.req, input.Plan, &actual, int(a.droneCargo))
	peers := a.relaySources[item]
	var sources []localDroneEndpoint
	if current := slots[item]; current != nil {
		sources = current.sources
		if !current.unknown && len(current.sinks) > 0 {
			peers = current.sinks
		}
	}
	shared := make(map[int]float64, len(peers))
	for _, p := range peers {
		shared[p.tower] = 0
	}
	for _, id := range slices.Sorted(maps.Keys(slots)) {
		g := slots[id]
		if id == item || g.unknown {
			continue
		}
		rate := g.transferRate()
		if rate <= 0 {
			continue
		}
		reserve := func(points, other []localDroneEndpoint) {
			for _, p := range points {
				if _, ok := shared[p.tower]; ok {
					shared[p.tower] += localDispatchLoad(a.req, p, other, rate, a.droneCargo, a.droneSpeed)
				}
			}
		}
		reserve(g.sources, g.sinks)
		reserve(g.sinks, g.sources)
	}
	if actual.WarperFeed == nil {
		farthest := ilsDroneArc(Position{}, Position{Longitude: math.Pi})
		trips := droneTripMinutes(farthest, a.droneSpeed) / a.droneCargo
		for _, station := range actual.Fleet {
			for _, c := range station.Cargo {
				shared[int(station.BuildingIndex)] += c.WarperRatePerMinute * trips
			}
		}
	}
	var result []inboundRecipient
	for _, peer := range peers {
		if peer.rate <= 0 {
			continue
		}
		point := inboundRecipient{position: a.req.Objects[peer.tower].First, rate: peer.rate, shared: shared[peer.tower]}
		for _, src := range sources {
			if src.tower != peer.tower && src.rate > 0 {
				arc := ilsDroneArc(point.position, a.req.Objects[src.tower].First)
				point.sources = append(point.sources, inboundLeg{src.rate, droneTripMinutes(arc, a.droneSpeed)})
			}
		}
		slices.SortFunc(point.sources, fartherInboundLeg)
		result = append(result, point)
	}
	return result
}

func fartherInboundLeg(a, b inboundLeg) int { return cmp.Compare(b.trip, a.trip) }

// rankIsolatedInbound 优先减小收发两端最忙塔的共享派机占用，同等时才按带量加权距离择近。
// 使用：一货多塔共用一次排序；新增塔沿用原来的几何、地形、间距、机位和供电实测。
func (a *fleetDispatch) rankIsolatedInbound(ctx context.Context, input ProductionRequest, proof industryplan.PlanetActual, c industryplan.InboundCargo, count int, actual []*industryplan.PlanetActual) {
	snapshot := proof
	if len(actual) > 0 && actual[0] != nil {
		snapshot = *actual[0]
		snapshot.InboundSinks = proof.InboundSinks
		snapshot.InboundCapacity = proof.InboundCapacity
	}
	peers := a.inboundRecipients(input, snapshot, c.ItemID)
	if len(peers) == 0 {
		return
	}
	one := a.rates[c.ItemID]
	all := min(c.RatePerMinute, float64(count)*one)
	// 复用专用塔格点和后续已占位置的游标，覆盖同一批真实候选。
	sites := a.rankedRelaySites(ctx, c.ItemID)
	legs := make([]inboundLeg, len(peers))
	for i := range sites {
		if i%256 == 0 && ctx.Err() != nil {
			return
		}
		site := &sites[i]
		var peak, cost float64
		for j, p := range peers {
			arc := ilsDroneArc(site.position, p.position)
			trip := droneTripMinutes(arc, a.droneSpeed)
			legs[j] = inboundLeg{p.rate, trip}
			peak = max(peak, p.shared+inboundLoad(p.sources, inboundLeg{all, trip}, p.rate, a.droneCargo))
			cost += min(p.rate, one) * arc
		}
		slices.SortFunc(legs, fartherInboundLeg)
		site.overflow = max(peak, inboundLoad(legs, inboundLeg{}, one, a.droneCargo))
		site.cost = cost
	}
	slices.SortStableFunc(sites, func(x, y relaySite) int {
		if c := cmp.Compare(x.overflow, y.overflow); c != 0 {
			return c
		}
		return cmp.Compare(x.cost, y.cost)
	})
}
