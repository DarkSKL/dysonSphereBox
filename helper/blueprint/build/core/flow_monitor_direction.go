package build

// 文件职责：由有向带链计算监测器实际朝向，消除路径构造的默认Yaw残留。
// 使用：选点与最终球面记录；边界：只调整监测器及其宿主带，不转动生产建筑，不猜测断开的宿主。

import (
	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/blueprint/internal/recordindex"
	"context"
	"fmt"
	"math"
)

// preserveFlowMonitorHosts 职责：保留实际监测器宿主及其有向带邻居；使用：带尾裁剪前；边界：按唯一同点实体确认身份，不依赖可能临时关闭的监测开关，不在丢失后猜测或重绑宿主。
func preserveFlowMonitorHosts(all []*placed, required map[*placed]bool) error {
	monitors := []*placed{}
	for _, entity := range all {
		if entity.record.ItemID == 2030 {
			monitors = append(monitors, entity)
		}
	}
	if len(monitors) == 0 {
		return nil
	}
	hosts := map[vector][]*placed{}
	previous := map[*placed][]*placed{}
	present := map[*placed]bool{}
	for _, entity := range all {
		present[entity] = true
		if surfaceIsBelt(entity.record.ItemID) {
			hosts[entity.a] = append(hosts[entity.a], entity)
			previous[entity.output] = append(previous[entity.output], entity)
		}
	}
	for _, entity := range monitors {
		host := entity.flowMonitorHost
		if host == nil {
			if len(hosts[entity.a]) != 1 {
				return &blueprint.Error{Code: "GEN_E_FLOW_MONITOR", Message: "带尾裁剪前监测器宿主缺失或不唯一"}
			}
			host = hosts[entity.a][0]
			entity.flowMonitorHost = host
		}
		if !present[host] || !surfaceIsBelt(host.record.ItemID) {
			return &blueprint.Error{Code: "GEN_E_FLOW_MONITOR", Message: "带尾裁剪前监测器的原始宿主已丢失"}
		}
		required[host] = true
		if host.output != nil && surfaceIsBelt(host.output.record.ItemID) {
			required[host.output] = true
		}
		for _, node := range previous[host] {
			required[node] = true
		}
	}
	return nil
}

// alignFlowMonitorDirections 职责：按同区同点唯一宿主的实际输送切线同步朝向；使用：几何检查前；边界：每次重新计算，不把历史Yaw相等当作真实方向证明。
func (b *builder) alignFlowMonitorDirections(ctx context.Context, encoding *surfaceEncoding, records []blueprint.Building, updatePlaced bool) error {
	var monitors []int
	for i := range records {
		if records[i].ItemID == 2030 {
			monitors = append(monitors, i)
		}
	}
	if len(monitors) == 0 {
		return nil
	}
	// 只索引监测器真正占用的位置。同一宿主的多个前驱不能猜成一条直线。
	type hostPosition struct {
		// area 职责：按区域分隔同点匹配；使用：监测器寻找宿主；边界：不跨区查找。
		area int8
		// point 职责：精确匹配游戏坐标；使用：确认宿主；边界：不按近似距离吸附。
		point blueprint.Point
	}
	wanted := make(map[hostPosition]int, len(monitors))
	for _, i := range monitors {
		wanted[hostPosition{records[i].AreaIndex, records[i].LocalOffset}] = -1
	}
	var indices recordindex.Index
	previous := make(map[int32]int, len(monitors))
	for i := range records {
		r := &records[i]
		indices.Add(r.Index)
		if !surfaceIsBelt(r.ItemID) {
			continue
		}
		key := hostPosition{r.AreaIndex, r.LocalOffset}
		if prior, ok := wanted[key]; ok {
			if prior == -1 {
				wanted[key] = i
			} else {
				wanted[key] = -2
			}
			previous[r.Index] = -1
		}
	}
	for i := range records {
		r := &records[i]
		if prior, ok := previous[r.OutputObjIdx]; ok && surfaceIsBelt(r.ItemID) {
			if prior == -1 {
				previous[r.OutputObjIdx] = i
			} else {
				previous[r.OutputObjIdx] = -2
			}
		}
	}
	if encoding == nil {
		encoding = newPlanarRuleEncoding()
	}
	world, err := encoding.surfaceWorldPositions(records)
	if err != nil {
		return err
	}
	for _, i := range monitors {
		if err := ctx.Err(); err != nil {
			return err
		}
		host, found := wanted[hostPosition{records[i].AreaIndex, records[i].LocalOffset}]
		if found && host == -2 {
			return &blueprint.Error{Code: "GEN_E_FLOW_MONITOR", Message: "监测器对应多个宿主带"}
		}
		if !found || host < 0 {
			return &blueprint.Error{Code: "GEN_E_FLOW_MONITOR", Message: fmt.Sprintf("监测器%d缺少宿主带", records[i].Index)}
		}
		point := func(index int) placement.Vector {
			return placement.Vector{world[index].x, world[index].y, world[index].z}
		}
		direction := placement.Vector{}
		if next, ok := indices.Lookup(records[host].OutputObjIdx); ok && surfaceIsBelt(records[next].ItemID) {
			direction = direction.Add(surfaceUnit(point(next).Sub(point(host))))
		}
		if before := previous[records[host].Index]; before >= 0 {
			direction = direction.Add(surfaceUnit(point(host).Sub(point(before))))
		}
		frame, err := encoding.recordPose(world[host], 0, 0, 0)
		if err != nil {
			return err
		}
		x, y := direction.Dot(frame.axes[0]), direction.Dot(frame.axes[2])
		if math.Hypot(x, y) < 1e-6 {
			return &blueprint.Error{Code: "GEN_E_FLOW_MONITOR", Message: "监测器宿主没有可识别的输送方向"}
		}
		yaw := float32(math.Mod(math.Atan2(x, y)*180/math.Pi+360, 360))
		for _, j := range []int{i, host} {
			records[j].Yaw, records[j].Yaw2 = yaw, yaw
			if updatePlaced {
				b.all[j].record.Yaw, b.all[j].record.Yaw2 = yaw, yaw
			}
		}
	}
	if encoding.plan != nil {
		encoding.plan.CollisionCoverage = "none"
	}
	return nil
}
