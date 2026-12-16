package build

// 文件职责：复核物流塔独立于静态建造盒的间距、物品槽及带端口规则。
// 使用：最终记录规则沙箱与球面候选检查；边界：只覆盖原版行星/星际物流塔，不将未知站点当作无限槽位。

import (
	"context"
	"fmt"
	"math"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/transport"
)

// surfaceStationDistanceLimit 复核同张图两个端点的专用站距，适用于塔和大型采矿机。
func surfaceStationDistanceLimit(left, right int16) float32 {
	return placement.StationSpacingSquared(left, right, true)
}

// surfaceIsStation 职责：识别生成器支持的两种原版物流塔；使用：站点规则分派；边界：不覆盖采矿站或轨道采集器。
func surfaceIsStation(item int16) bool { return item == 2103 || item == 2104 }

// surfaceStationConflict 职责：用空间索引检查所有塔对的最小间距；使用：平面/球面最终位置；边界：单精度计算，阈值相等允许，取消立即返回。
func surfaceStationConflict(ctx context.Context, records []blueprint.Building, positions []vector) (int, int, error) {
	if len(records) != len(positions) {
		return -1, -1, fmt.Errorf("物流塔坐标数量不一致")
	}
	occupied := worldPointSpatialIndex{}
	for i, record := range records {
		if ctx.Err() != nil {
			return -1, -1, ctx.Err()
		}
		if !placement.HasStationSpacing(record.ItemID) {
			continue
		}
		point := positions[i]
		found := -1
		occupied.any(worldSpatialNeighbors(point, 29), func(j int) bool {
			if surfacePowerDistanceSquared(point, positions[j]) < surfaceStationDistanceLimit(record.ItemID, records[j].ItemID) {
				found = j
				return true
			}
			return false
		})
		if found >= 0 {
			return found, i, nil
		}
		occupied.addPoint(point, 29, i)
	}
	return -1, -1, nil
}

// validateSurfaceStationSpacing 职责：验证最终记录中的 TowerTooClose；使用：动态设施共同出口；边界：不以建造盒不相交代替塔最小间距。
func (encoding *surfaceEncoding) validateSurfaceStationSpacing(ctx context.Context, records []blueprint.Building) error {
	positions, err := encoding.surfaceWorldPositions(records)
	if err != nil {
		return err
	}
	left, right, err := surfaceStationConflict(ctx, records, positions)
	if err != nil {
		return &blueprint.Error{Code: "GEN_E_TIMEOUT", Message: "物流塔间距检查已取消或超时"}
	}
	if left >= 0 {
		return &blueprint.Error{Code: "GEN_E_COLLISION", Message: fmt.Sprintf("物流塔相隔太近：建筑 %d 与 %d，距离 %.3f 米，小于 %g 米", records[left].Index, records[right].Index, math.Sqrt(float64(surfacePowerDistanceSquared(positions[left], positions[right]))), math.Sqrt(float64(surfaceStationDistanceLimit(records[left].ItemID, records[right].ItemID))))}
	}
	return nil
}

// validateStationPorts 职责：复核连接到塔的真实带端口、方向及筛选槽；使用：最终编号后；边界：未用端口不冒充供货，网络运输仍需外界机队与电力。
func validateStationPorts(ctx context.Context, records []blueprint.Building, warperStock int) error {
	byIndex := make(map[int32]int, len(records))
	for i, record := range records {
		byIndex[record.Index] = i
		if !surfaceIsStation(record.ItemID) {
			continue
		}
		if len(record.Parameters) != 2048 {
			return &blueprint.Error{Code: "GEN_E_STATION_PORT", Message: fmt.Sprintf("物流塔 %d 缺少完整物品槽和端口参数", record.Index)}
		}
		kinds, err := transport.StationItemKindLimit(int(record.ItemID))
		if err != nil {
			return err
		}
		capacity, err := transport.StationItemCapacity(int(record.ItemID))
		if err != nil {
			return err
		}
		seen := map[int32]bool{}
		for slot := 0; slot < 5; slot++ {
			base := slot * 6
			item := record.Parameters[base]
			if item == 0 {
				continue
			}
			role, remote, count := record.Parameters[base+1], record.Parameters[base+2], record.Parameters[base+3]
			if slot >= kinds || item < 0 || seen[item] || role < 0 || role > 2 || remote < 0 || remote > 2 || count < 0 || int(count) > capacity {
				return &blueprint.Error{Code: "GEN_E_STATION_PORT", Message: fmt.Sprintf("物流塔 %d 物品槽 %d 的物品、角色或零科技容量不合法", record.Index, slot)}
			}
			seen[item] = true
		}
		if warperStock > 0 && record.ItemID == 2104 {
			if err := validateStationWarperSlot(record, kinds, warperStock); err != nil {
				return err
			}
		}
	}
	used := map[[2]int32]bool{}
	for _, record := range records {
		if ctx.Err() != nil {
			return &blueprint.Error{Code: "GEN_E_TIMEOUT", Message: "物流塔端口检查已取消或超时"}
		}
		if !surfaceIsBelt(record.ItemID) {
			continue
		}
		for end, connection := range []int32{record.InputObjIdx, record.OutputObjIdx} {
			j, exists := byIndex[connection]
			if !exists || !surfaceIsStation(records[j].ItemID) {
				continue
			}
			tower := records[j]
			ports, err := transport.StationPortCount(int(tower.ItemID))
			if err != nil {
				return err
			}
			slot, direction := record.InputFromSlot, int32(1)
			if end == 1 {
				slot, direction = record.OutputToSlot, 2
			}
			key := [2]int32{tower.Index, int32(slot)}
			if slot < 0 || int(slot) >= ports || used[key] {
				return &blueprint.Error{Code: "GEN_E_STATION_PORT", Message: fmt.Sprintf("传送带 %d 使用了物流塔 %d 的重复或无效端口 %d", record.Index, tower.Index, slot)}
			}
			used[key] = true
			base := 192 + int(slot)*4
			filter := tower.Parameters[base+1]
			kinds, err := transport.StationItemKindLimit(int(tower.ItemID))
			if err != nil {
				return err
			}
			itemMatches := filter == 0
			if end == 0 {
				// 真实出带可从需求槽供给机器，也可从供货库存槽导出副产物。
				// 机器需求角色仍由validateStationLink校验，回收供货角色由独立实体链校验。
				itemMatches = len(record.Parameters) > 0 && filter > 0 && int(filter) <= kinds && tower.Parameters[(filter-1)*6] == record.Parameters[0] && (tower.Parameters[(filter-1)*6+1] == 1 || tower.Parameters[(filter-1)*6+1] == 2)
			} else if itemMatches {
				// 允许本地或星际供应槽接收入带。独立矿路也允许直接入库，纯仓储不能冒充物流供应。
				itemMatches = false
				if len(record.Parameters) > 0 && record.Parameters[0] > 0 {
					for itemIndex := 0; itemIndex < kinds; itemIndex++ {
						p := tower.Parameters[itemIndex*6:]
						if p[0] != record.Parameters[0] {
							continue
						}
						localStorage := tower.ItemID == 2104 && p[1] == 0 && p[3] > 0
						if p[1] == 1 || localStorage && (p[2] == 1 || p[2] == 0 && directMiningBelt(records, byIndex, record)) {
							itemMatches = true
							break
						}
					}
				}
			}
			if tower.Parameters[base] != direction || !itemMatches {
				return &blueprint.Error{Code: "GEN_E_STATION_PORT", Message: fmt.Sprintf("传送带 %d 与物流塔 %d 端口 %d 的方向或物品筛选不一致", record.Index, tower.Index, slot)}
			}
		}
	}
	return nil
}

// directMiningBelt 只接受矿机、抽水站或油井直连的连续带，不放宽制造、分流和普通物流塔的供给校验。
func directMiningBelt(records []blueprint.Building, byIndex map[int32]int, end blueprint.Building) bool {
	for {
		if end.InputObjIdx >= 0 {
			source, ok := byIndex[end.InputObjIdx]
			if !ok {
				return false
			}
			switch records[source].ItemID {
			case 2301, 2316, 2306, 2307:
				return true
			}
			return false
		}
		previous, ok := byIndex[end.Index-1]
		if !ok || !surfaceIsBelt(records[previous].ItemID) || records[previous].OutputObjIdx != end.Index {
			return false
		}
		end = records[previous]
	}
}
