package planet

import (
	"math"

	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/saveanalysis/galaxy"
)

// savedConstructionRequest 从同一星球存档恢复施工地表和障碍，不附加当前订单未来新建的实体。
func savedConstructionRequest(input ProductionRequest, catalog *placement.Catalog) (Request, error) {
	plan, detail, options := input.Plan, input.Resources, input.Options
	fail := func(item int, code, message string) (Request, error) {
		return Request{}, &Error{PlanetID: plan.PlanetID, Item: item, Code: code, Message: message}
	}
	if plan.PlanetID <= 0 || plan.PlanetID != detail.Planet.PlanetID {
		return fail(0, "PLANET_SNAPSHOT", "规划与资源详情不属于同一已验证星球")
	}
	if detail.Planet.Gas {
		return fail(0, "PLANET_GAS_NATIVE_UNSUPPORTED", "原版 25955035 在气态巨星禁用蓝图粘贴")
	}
	for _, resource := range detail.Planet.Resources {
		if resource.Kind == "gas" {
			return fail(0, "PLANET_GAS_NATIVE_UNSUPPORTED", "原版 25955035 在气态巨星禁用蓝图粘贴")
		}
	}
	request := Request{PlanetID: plan.PlanetID, Name: options.Name, GameVersion: options.GameVersion, Foundation: options.Foundation}
	request.projectedPoleRepair = plan.Power != nil && (len(plan.Power.Sources) > 0 || plan.Power.ExternalGridMW > 0 || plan.Power.FuelItemID > 0)
	if options.subdivision != nil {
		request.avoidFinalPole = options.subdivision.avoidFinalPole
	}
	if point := detail.SpaceCapsule; point != nil {
		if _, err := savePosition(*point); err != nil {
			return fail(0, "PLANET_CAPSULE_POSITION", "母星太空舱仍存在，存档缺少可定位的出生点")
		}
		request.spaceCapsule = point
	}
	request.geothermal = func(p Position) bool { return geothermalSite(input, p) }
	for _, zone := range detail.RelayZones {
		position, err := savePosition(zone.Position)
		if err != nil || zone.PlanetID != plan.PlanetID || !(zone.Radius > 0 && zone.Radius <= 100) {
			return fail(0, "PLANET_RELAY_ZONE", "存档黑雾基地的中心或活动范围无效")
		}
		position.Height = 0
		request.Obstacles = append(request.Obstacles, Obstacle{Position: position, Radius: zone.Radius, surfaceOnly: true})
	}
	for _, enemy := range detail.GroundEnemies {
		for _, box := range savedEnemyBoxes(enemy) {
			center, err := savePosition(galaxy.Vector{X: box.Center[0], Y: box.Center[1], Z: box.Center[2]})
			if err != nil {
				return fail(0, "PLANET_SNAPSHOT", "存档敌方建筑碰撞盒中心无效")
			}
			request.Obstacles = append(request.Obstacles, Obstacle{
				Position: center, Radius: math.Sqrt(box.HalfSize.Dot(box.HalfSize)), enemyBox: &box,
			})
		}
	}
	if terrain := detail.Terrain; terrain.WaterItemID != nil && terrain.WaterHeight != nil {
		dry := *terrain.WaterItemID == 0
		_, sampled := terrain.HeightAt(galaxy.Vector{X: 1})
		request.TerrainKnown = dry || sampled
		if sampled {
			request.groundPad = func(p Position) bool {
				h, known := surfaceRadiusAt(terrain, p)
				// 44 号电杆和 50 号塔的 landOffset 均为零。即使在液面以上也可能因支脚悬空而失败。
				return known && h >= 199.70 && (dry || h >= 200+*terrain.WaterHeight-.27)
			}
		}
		if !dry {
			request.pumpSite = func(p Position, yaw float64) bool {
				return pumpSurfaceFits(p, yaw, terrain)
			}
			request.wet = func(p Position) (bool, bool) {
				point, err := world(p)
				if err != nil {
					return false, false
				}
				height, ok := terrain.HeightAt(galaxy.Vector{X: float64(point.X), Y: float64(point.Y), Z: float64(point.Z)})
				delta := height - *terrain.WaterHeight
				// 原版地形黄金样本曾记录算法 3 最多 3 厘米差异，取 5 厘米保守留量。
				if !ok || math.Abs(delta) <= .05 {
					return false, false
				}
				return delta < 0, true
			}
		}
	}
	if !request.TerrainKnown {
		return fail(0, "PLANET_TERRAIN_UNKNOWN", "存档未提供足以核对建设落点的地表和液面")
	}
	if request.Foundation != "" && request.Foundation != "none" && detail.VeinSource == "unknown" {
		return fail(0, "PLANET_VEINS_UNKNOWN", "矿点位置未知，无法保证铺设地基时保留矿点")
	}
	if request.Foundation != "" && request.Foundation != "none" {
		if err := configureTerrainReform(&request, detail.Terrain); err != nil {
			return fail(0, "PLANET_FOUNDATION_SNAPSHOT", err.Error())
		}
	}
	occupancyRadii := map[int16]float64{}
	for _, hole := range detail.GeothermalHoles {
		p, err := savePosition(hole)
		if err != nil {
			return fail(0, "PLANET_SNAPSHOT", err.Error())
		}
		// 模型 406 的建造盒水平半宽 6、半长 5.75，中心向后偏 0.8 米。
		p.Height = 0
		request.Obstacles = append(request.Obstacles, Obstacle{Position: p, Radius: math.Hypot(6, 5.75+.8)})
	}
	for _, entry := range detail.Buildings {
		point, err := savePosition(entry.Position)
		if err != nil {
			return fail(int(entry.ItemID), "PLANET_SNAPSHOT", err.Error())
		}
		item := int16(entry.ItemID)
		radius := occupancyRadii[item]
		if radius == 0 {
			radius = occupancyRadius(catalog, item)
			occupancyRadii[item] = radius
		}
		request.Obstacles = append(request.Obstacles, Obstacle{Position: point, Radius: radius, stationItem: item})
		if end, err := savePosition(entry.EndPosition); err == nil && end != point {
			request.Obstacles = append(request.Obstacles, Obstacle{Position: end, Radius: radius})
		}
	}
	for _, vein := range detail.Veins {
		request.protectVein(vein)
	}
	return request, nil
}
