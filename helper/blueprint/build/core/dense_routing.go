package build

// 文件职责：按密铺同次粘贴规则为全场A*登记实际节点占位，避免旧整格近似吞掉低层轨道间的可用空间。
// 使用：dense专用路由；边界：静态建造盒和节点合并仍检查，球面与臂-臂最终规则不放宽；不代表已有世界实体可互穿。

import (
	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/placement"
	"context"
	"math"
)

// denseTransportObstacles 职责：以实际格距与原版带节点半径构造静态障碍；使用：密铺候选路径；边界：不缩小原型建造盒，未知模型直接失败。
func denseTransportObstacles(ctx context.Context, entities []*placed) (map[vector]bool, error) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		return nil, err
	}
	encoding := newPlanarRuleEncoding()
	done := ctx.Done()
	// 大型物流塔的占位可能超过上千格。按实际盒体积预留散列表，不以设备数量推断碰撞结果。
	boxes := make([]placement.Box, 0, min(128, len(entities)/8))
	estimate := 0
	const height, radius = 1.3333333, .23
	for _, entity := range entities {
		if generationCancelled(done) {
			return nil, &blueprint.Error{Code: "GEN_E_TIMEOUT", Message: "密铺实际占位登记已取消或超时"}
		}
		if surfaceIsBelt(entity.record.ItemID) || entity.record.ItemID >= 2011 && entity.record.ItemID <= 2014 {
			continue
		}
		shapes, err := catalog.Shapes(entity.record.ItemID, entity.record.ModelIndex)
		if err != nil {
			return nil, err
		}
		origin := vector{entity.a.x * planarGridLength, entity.a.z*height + .2, entity.a.y * planarGridLength}
		for _, shape := range shapes {
			box, err := encoding.colliderBox(origin, entity.record.Yaw, shape)
			if err != nil {
				return nil, err
			}
			boxes = append(boxes, box)
			extent := box.HalfSize
			estimate += int(math.Ceil(8 * extent[0] * extent[1] * extent[2] / (planarGridLength * planarGridLength * height)))
		}
	}
	// 预估仅决定初始容量。实际登记仍逐格计算点到定向盒的精确距离，超过上限时正常增长。
	blocked := make(map[vector]bool, min(estimate, 1<<16))
	for _, box := range boxes {
		if generationCancelled(done) {
			return nil, &blueprint.Error{Code: "GEN_E_TIMEOUT", Message: "密铺实际占位登记已取消或超时"}
		}
		low, high := box.Bounds()
		for x := math.Floor((low[0] - radius) / planarGridLength); x <= math.Ceil((high[0]+radius)/planarGridLength); x++ {
			for y := math.Floor((low[2] - radius) / planarGridLength); y <= math.Ceil((high[2]+radius)/planarGridLength); y++ {
				for z := math.Max(0, math.Floor((low[1]-radius-.4)/height)); z <= math.Ceil((high[1]+radius-.4)/height); z++ {
					point := placement.Vector{x * planarGridLength, z*height + .4, y * planarGridLength}
					if box.SegmentDistanceSquared(point, point) < radius*radius {
						blocked[vector{x, y, z}] = true
					}
				}
			}
		}
	}
	return blocked, nil
}

// blockDenseBeltNode 职责：统一登记已占用的传送带位置，防止不同路线在半层点合并。
// 使用：接线前固定的轨道、接线后的新带节和预留塔口都按本次寻路的高度步长入表。
// 边界：平面采用 0.35 米节点净距，已有球面索引时按投影计算。不能阻塞整条相邻线路。
func (env *transportEnvironment) blockDenseBeltNode(point vector) {
	block := func(cell vector) { env.setTransportCellBlocked(cell, true) }
	if env.disableVerticalBelts {
		if env.densePorts != nil && env.densePorts.polarFrame != nil {
			env.densePorts.visitBlockedNodes(point, block)
			return
		}
		visitBeltLevels(point, .5, block)
		return
	}
	visitBeltLevels(point, 1, block)
}

// visitBeltLevels 职责：按当前网格的高度间距登记实际净距冲突。使用：平面节点和临时前后缀。
// 边界：半层仅影响枚举步长，物理间距与整层规则相同。
func visitBeltLevels(point vector, step float64, block func(vector)) {
	for x := math.Floor(point.x); x <= math.Ceil(point.x); x++ {
		for y := math.Floor(point.y); y <= math.Ceil(point.y); y++ {
			for z := math.Max(0, math.Floor(point.z)); z <= math.Ceil(point.z); z += step {
				dx, dy, dz := (x-point.x)*planarGridLength, (y-point.y)*planarGridLength, (z-point.z)*1.3333333
				if dx*dx+dy*dy+dz*dz < .35*.35 {
					block(vector{x, y, z})
				}
			}
		}
	}
}
