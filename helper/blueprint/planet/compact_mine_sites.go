package planet

// 文件职责：对矿料接收工区的新址核算所有供塔的派机峰值。
// 使用：最多七种转动角度，每种三十二个经度。边界：只筛选一个施工提示，不削减补给和发船中继的保留量。

import (
	"cmp"
	"context"
	"math"
	"slices"

	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan/search"
)

// findMineSite 职责：共用真实的逐程取整和远端优先配载，对旧的所有供方整塔重算。
// 使用：全部供塔都不过载后，优先靠近其余同料制造端，减少同产出中继的离散距离。
// 边界：固定保留矿区、船队与所有原址占地。新址必须另查交叉高带、分拣器跨矿和地形。
func (r *CompactFleetRepair) findMineSite(ctx context.Context, req *Request, catalog *placement.Catalog, o ProductionOptions, b dispatchConflict, objects []Object) bool {
	g := b.slots[r.Mine.Item]
	moved := map[int]int{}
	for i, obj := range objects {
		if obj.Building.ItemID == 2104 {
			moved[int(obj.Building.Index)] = i
		}
	}
	endpoints := slices.Clone(g.sinks)
	view := &Request{Objects: make([]Object, len(endpoints))}
	var mobile, fixed []int
	for i, d := range endpoints {
		view.Objects[i].First = req.Objects[d.tower].First
		endpoints[i].tower = i
		if _, ok := moved[d.tower]; ok {
			mobile = append(mobile, i)
		} else if d.required > 0 {
			fixed = append(fixed, i)
		}
	}
	if len(mobile) != len(r.Mine.Receivers) {
		return false
	}
	type site struct {
		latitude, shift int
		peak, reach     float64
	}
	var sites []site
	scratch := make([]droneDelivery, 0, len(endpoints))
	trial := make([]Object, len(objects))
	towers := make([]Object, len(mobile))
	occupied := manufacturingObstacles(req, catalog, false)
	for _, latitude := range []int{0, 12, -12, 24, -24, 36, -36} {
		if search.Checkpoint(ctx) != nil {
			return false
		}
		copy(trial, objects)
		turnMineObjects(trial, latitude)
		for k := 1; k <= 32; k++ {
			if ctx.Err() != nil {
				return false
			}
			shift := k * 1000 / 32
			delta := 2 * math.Pi * float64(shift) / 1000
			reach := 0.
			for n, i := range mobile {
				towers[n] = trial[moved[g.sinks[i].tower]]
				pos := towers[n].First
				pos.Longitude += delta
				view.Objects[i].First = pos
				towers[n].First, towers[n].Second = pos, pos
				for _, j := range fixed {
					reach = max(reach, ilsDroneArc(pos, view.Objects[j].First))
				}
			}
			// 供需已核对无同塔，用负编号保留每一个对端，包括非制造接货和完整中继。
			peak := 0.
			for _, s := range g.sources {
				if s.rate <= 0 {
					continue
				}
				load := dispatchLoadAt(view, req.Objects[s.tower].First, -1, endpoints, min(g.rate, s.rate), float64(o.DroneCargo), o.DroneSpeed, scratch)
				peak = max(peak, b.fleet[s.tower]-s.load+load)
				if peak > 99 {
					break
				}
			}
			if peak > 0 && peak <= 99 && !placementConflict(towers, occupied, catalog) && !req.terrainConflict(towers, catalog) {
				sites = append(sites, site{latitude, shift, peak, reach})
			}
		}
	}
	if len(sites) == 0 {
		return false
	}
	slices.SortStableFunc(sites, func(a, b site) int {
		if n := cmp.Compare(a.reach, b.reach); n != 0 {
			return n
		}
		return cmp.Compare(a.peak, b.peak)
	})
	occupied.addElevatedBeltObstacles(req.Objects, catalog)
	// 站距、地形和供方机位合格后，最多实查前二十四个位置的完整带路。
	for _, s := range sites[:min(len(sites), 24)] {
		if search.Checkpoint(ctx) != nil {
			return false
		}
		copy(trial, objects)
		turnMineObjects(trial, s.latitude)
		rotateCompactModule(trial, s.shift, 1000)
		if !req.siteOccupied(ctx, trial, occupied, catalog) && !req.terrainConflict(trial, catalog) {
			r.Mine.Latitude, r.Shift = s.latitude, s.shift
			return true
		}
	}
	return false
}
