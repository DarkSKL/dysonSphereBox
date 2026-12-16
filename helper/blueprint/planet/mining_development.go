package planet

// 文件职责：为充分开发的施工星接入订单没有使用的矿种、矿堆和油井。
// 使用：必需矿路已经接通后，按矿种轮流开采。
// 边界：只追加有真实出带和库存塔的设施，不向订单的制造、配送或净交付端口加量。

import (
	"context"
	"math"
	"slices"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
)

// reserveMiningModule 标记只接矿区带路的仓储塔，不能拿它补齐订单的星际船位。
const reserveMiningModule = "额外采集仓储"

// developPlanet 优先让尚未开采的资源各接一条线，再覆盖剩余矿点。无限液面只为缺少采集的液种建一条线。
func (exp *clusterMining) developPlanet(ctx context.Context, req *Request, input ProductionRequest, mining []MiningCoverage, catalog *placement.Catalog, limit int) ([]MiningCoverage, error) {
	settings := *input.Options.DevelopResources
	if settings.FacilityID == 0 {
		settings.FacilityID = 2301
	}
	if settings.SpeedMultiplier == 0 {
		settings.SpeedMultiplier = 1
	}
	if settings.FacilityID == 2316 && settings.FacilityMultiplier == 0 {
		settings.FacilityMultiplier = 3
	}
	used := map[int]bool{}
	for _, row := range mining {
		used[row.ItemID] = true
	}
	infinite := map[int]bool{}
	for _, r := range input.Resources.Planet.Resources {
		infinite[int(r.ItemID)] = r.Infinite
	}
	points := clusterPoints(req, input, mining)
	var sources []clusterSource
	seen := map[int]bool{}
	add := func(id, facility int, kind string) {
		if seen[id] {
			return
		}
		seen[id] = true
		m := industryplan.Mine{ItemID: id, Kind: kind, FacilityID: facility, SpeedMultiplier: settings.SpeedMultiplier, FacilityMultiplier: 1}
		if facility == 2316 {
			m.FacilityMultiplier = settings.FacilityMultiplier
		}
		sources = append(sources, clusterSource{mine: m, owners: 1, infinite: infinite[id]})
	}
	for _, p := range points {
		if p.occupied || p.newMiners > 0 && !settings.MaximizeOutput {
			continue
		}
		if p.kind == 7 {
			if p.rate > 0 {
				add(int(p.item), 2307, "oil")
			}
		} else {
			add(int(p.item), settings.FacilityID, "solid")
		}
	}
	if water := input.Resources.Terrain.WaterItemID; water != nil && req.wet != nil && (*water == 1000 || *water == 1116) && !used[int(*water)] {
		add(int(*water), 2306, "liquid")
	}
	if len(sources) == 0 {
		return mining, nil
	}
	slices.SortStableFunc(sources, func(a, b clusterSource) int {
		if used[a.mine.ItemID] == used[b.mine.ItemID] {
			return 0
		}
		if used[a.mine.ItemID] {
			return 1
		}
		return -1
	})
	reach := float64(minerScanRadius)
	if settings.FacilityID == 2316 {
		reach = max(reach, recordRadius(catalog, blueprint.Building{ItemID: 2316, ModelIndex: 256})+2)
	}
	neighbors := indexVeinNeighborhoods(points, reach)
	surface := newMinerSurface(*req, catalog)
	input.Options.nearMineTowers = true
	// 仓储塔不发船，也不向主物流网请求翘曲器。
	input.Options.Setting.RequestStationWarpers = false
	for exp.placed < limit {
		before := exp.placed
		for i := range sources {
			if exp.placed >= limit {
				break
			}
			src := &sources[i]
			if src.exhausted {
				continue
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			mine := src.mine
			var route []Object
			var ids []int
			var rate float64
			var err error
			switch mine.FacilityID {
			case 2307:
				route, ids, rate, err = findOilOnSurface(ctx, *req, input.Options, mine, points, catalog, false, surface)
			case 2306:
				route, rate, err = findLiquidOnSurface(ctx, *req, input, mine, catalog, false, &liquidSiteCursor{}, surface)
				src.exhausted = true
			default:
				// 先让矿点独占。仅最大化产出时，普通矿机才继续使用允许的共采名额。
				for {
					route, ids, rate, err = findMiner(ctx, *req, input.Options, mine, points, neighbors, catalog, false, math.Inf(1), 0, src.owners, &src.search, false, surface)
					if err == nil && len(route) == 0 {
						route, ids, rate, err = findMiner(ctx, *req, input.Options, mine, points, neighbors, catalog, false, math.Inf(1), 0, src.owners, &src.search, true, surface)
					}
					if err != nil || len(route) > 0 || !settings.MaximizeOutput || mine.FacilityID != 2301 || src.owners != 1 {
						break
					}
					src.owners = industryplan.MaxOrdinaryMinersPerVein
				}
			}
			if err != nil {
				return nil, err
			}
			if len(route) == 0 || rate <= 0 {
				src.exhausted = true
				src.search = minerSearch{}
				continue
			}
			row, _, _ := recordMineCoverage(len(req.Objects), mine, route[0].First, points, ids, rate, src.infinite)
			// 原版矿路的第二个实体为直连星际塔。双仓储避免额外矿石抢占主单供需和本地配送。
			station := route[1].Building.Parameters
			station[1], station[2] = 0, 0
			route[1].Module = reserveMiningModule
			row.ReserveStorage = int(station[3])
			mining = append(mining, row)
			req.Objects = append(req.Objects, route...)
			surface.add(route, catalog)
			exp.placed++
		}
		if exp.placed == before {
			break
		}
	}
	return mining, ctx.Err()
}
