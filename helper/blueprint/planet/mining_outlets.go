package planet

// 文件职责：按原版设备端口接出大型采矿机的额外矿流。使用：最大化采矿时复用已接通的中心线和同一座塔。边界：仅计算有独立完整带链的槽位。

import (
	"math"
	"slices"

	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
)

// miningOutletCount 给出当前施工策略允许搜索的正面出带数。普通矿机和未启用最大化的订单沿用单带。
func miningOutletCount(options ProductionOptions, facility int) int {
	if facility == 2316 && options.multiBeltMining {
		return industryplan.MaxLargeMinerOutlets
	}
	return 1
}

// addMinerSideBelts 以核验过的中心带为基准，按两端原型侧口布置独立直带；每条都须通过矿物、地形与障碍检查。
func (req *Request) addMinerSideBelts(route []Object, occupied, minerals obstacleIndex, catalog *placement.Catalog, production, beltCapacity float64) ([]Object, int) {
	miner, tower := route[0].Building, route[1].Building
	minerShape, err := catalog.Geometry(miner.ItemID, miner.ModelIndex)
	if err != nil || len(minerShape.PortPoses) < 3 {
		return route, 1
	}
	towerShape, err := catalog.Geometry(tower.ItemID, tower.ModelIndex)
	if err != nil || len(towerShape.PortPoses) < 12 {
		return route, 1
	}
	center := route[2:]
	centerSlot := int(center[len(center)-1].Building.OutputToSlot)
	angle := float64(miner.Yaw) * math.Pi / 180
	east, north := math.Round(math.Sin(angle)), math.Round(math.Cos(angle))
	radius := recordRadius(catalog, center[0].Building)
	lanes := 1
	for _, port := range [...]int{0, 2} {
		slot := centerSlot + port - 1
		side := float64(minerShape.PortPoses[port].Position[0])
		tail := towerShape.PortPoses[slot].Position
		endSide := north*float64(tail[0]) - east*float64(tail[2])
		start := len(route)
		for j, obj := range center {
			last := j == len(center)-1
			lateral := side
			if last {
				lateral = endSide
			}
			p := obj.First
			p.Longitude += north * lateral / (200 * math.Cos(p.Latitude))
			p.Latitude -= east * lateral / 200
			obj.First, obj.Second = p, p
			b := &obj.Building
			b.Index = miner.Index + int32(start+j)
			b.OutputObjIdx = b.Index + 1
			if j == 0 {
				b.InputFromSlot = int8(port)
			}
			if last {
				b.OutputObjIdx, b.OutputToSlot = tower.Index, int8(slot)
			}
			pt, err := world(p)
			if err != nil || !validPosition(p) || occupied.conflicts(pt, radius) || minerals.conflicts(pt, .45) || req.terrainConflict([]Object{obj}, catalog) {
				break
			}
			route = append(route, obj)
		}
		if len(route)-start != len(center) || occupied.surfaceRouteConflict(route[start:], catalog) >= 0 {
			route = route[:start]
			continue
		}
		if lanes == 1 {
			// 候选矿机共用初始参数；仅已连接的这台矿机启用对应的库存出口。
			route[0].Building.Parameters = slices.Clone(miner.Parameters)
		}
		route[0].Building.Parameters[192+4*port], route[0].Building.Parameters[193+4*port] = 1, 1
		route[1].Building.Parameters[192+4*slot] = 2
		lanes++
		if production <= float64(lanes)*beltCapacity {
			break
		}
	}
	return route, lanes
}
