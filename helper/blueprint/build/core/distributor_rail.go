package build

// 文件职责：把两座实际供需箱与两侧双排组成进出料均已闭合的刚性单元。
// 使用：机器、箱体和运力份额均已确定之后。边界：仅连接相邻同层端点，不替代原生球面、连通和容量终检。

import (
	"context"
	"fmt"
	"math"
	"slices"
)

// distributorRailSlots 职责：为每个独占箱面选择连续的真实槽。
// 使用：进料从上往下取槽，出料从下往上取槽，对侧经半圈旋转后仍与对应轨同高。
// 边界：数量由原箱臂规划限制在一到三根，不跨面对冲。
func distributorRailSlots(count int, input, opposite bool) []int {
	if input != opposite {
		return []int{11, 10, 9}[:count]
	}
	return []int{9, 10, 11}[:count]
}

// mirrorDistributorRow 职责：把左侧机排沿横轴方向镜像并映射到对应的真实槽号。
// 使用：六槽标准机排。边界：不改变物料、实体连接、分拣器跨度或设备自身朝向。
func mirrorDistributorRow(unit denseSpatialUnit, conf geometry) error {
	mirror := func(slot int8) (int8, error) {
		index := slices.Index(conf.Slots[:], slot)
		if index < 0 {
			return 0, railLayoutError("分拣器未绑定已核对槽位")
		}
		// 上下两面各三槽，保留中槽，交换每一面的左右槽。
		return conf.Slots[index/3*3+2-index%3], nil
	}
	for _, e := range unit.entities {
		switch {
		case surfaceIsBelt(e.record.ItemID), e.record.RecipeID > 0 && e.record.Yaw == conf.Yaw:
		case e.record.ItemID >= 2011 && e.record.ItemID <= 2014 && e.input != nil && e.output != nil:
			var err error
			if e.input.record.RecipeID > 0 && surfaceIsBelt(e.output.record.ItemID) {
				e.record.InputFromSlot, err = mirror(e.record.InputFromSlot)
			} else if e.output.record.RecipeID > 0 && surfaceIsBelt(e.input.record.ItemID) {
				e.record.OutputToSlot, err = mirror(e.record.OutputToSlot)
			} else {
				return railLayoutError("存在非机带分拣器")
			}
			if err != nil {
				return err
			}
		default:
			return railLayoutError("存在不支持镜像的附件")
		}
		e.a.x, e.b.x = -e.a.x, -e.b.x
		e.densityCargo.relative.x = -e.densityCargo.relative.x
	}
	return nil
}

// joinDistributorPort 职责：按相邻格连接已经对齐的带端。使用：单料独占接口。
// 边界：拒绝共享或已接线端点，不附加斜线和转角。
func joinDistributorPort(r *transportRoute) error {
	a, c := r.start, r.end
	if a == nil || c == nil || !surfaceIsBelt(a.record.ItemID) || !surfaceIsBelt(c.record.ItemID) ||
		a.output != nil || r.placedJoin || r.cascade != nil || r.priorityInput != nil || r.routingEntry != nil ||
		len(r.path) == 0 || r.path[len(r.path)-1] != a ||
		math.Abs(a.a.x-c.a.x) != 1 || a.a.y != c.a.y || a.a.z != c.a.z {
		return railLayoutError("机排端点未独占或未逐格对齐")
	}
	connect(a, c)
	r.path = append(r.path, c)
	r.placedJoin = true
	return nil
}

// orientDistributorRails 职责：由真实去向统一带节和末端箭头朝向。使用：两端连接完成之后。
// 边界：仅允许同层且水平或竖直的非退化线段，不用视觉方向掩盖实物斜接。
func orientDistributorRails(entities []*placed) error {
	for _, e := range entities {
		if !surfaceIsBelt(e.record.ItemID) || e.output == nil {
			continue
		}
		next := e.output
		dx, dy := next.a.x-e.a.x, next.a.y-e.a.y
		if !surfaceIsBelt(next.record.ItemID) || e.a.z != next.a.z || (dx == 0) == (dy == 0) {
			return railLayoutError("闭合轨含斜向、跨层或零长连接")
		}
		yaw := machineDirectYaw(dx, dy)
		e.record.Yaw, e.record.Yaw2 = yaw, yaw
		if next.output == nil {
			next.record.Yaw, next.record.Yaw2 = yaw, yaw
		}
	}
	return nil
}

// buildDistributorRails 职责：按同一机排的实际输入输出指针装配两侧箱面。
// 使用：全局装箱和电塔预置之前，完成全部真实端口的连续连接。
// 边界：任一多路共享、缺失、流向或对位异常即拒绝整个私有候选，原候选保持完整。
// 逻辑流：1. 核对每个箱面独占份额 => 2. 按机排调整镜像与间距 => 3. 由实物端点反推箱距 => 4. 成对提交刚体。
func (b *builder) buildDistributorRails(ctx context.Context, units []denseSpatialUnit) ([]denseSpatialUnit, error) {
	source := make(map[*transportRow]denseSpatialUnit)
	for _, u := range units {
		if u.row != nil {
			source[u.row] = u
		}
	}
	var supplies, outputs []*denseFlyBoundaryStore
	for _, store := range b.denseFlyBlackbox.stores {
		if len(store.ports) != 2 {
			return nil, railLayoutError("原料和产物箱应各有两面")
		}
		for _, port := range store.ports {
			if port.endpoint == nil || len(port.routes) != 1 || len(port.endpoint.arms) < 1 || len(port.endpoint.arms) > 3 {
				return nil, railLayoutError("箱面应独占一组地面带")
			}
		}
		if store.input {
			supplies = append(supplies, store)
		} else {
			outputs = append(outputs, store)
		}
	}
	pairs := len(supplies)
	if pairs == 0 || len(source) != 2*pairs || len(outputs) != pairs || len(units) != 4*pairs || len(b.transportRoutes) != 4*pairs {
		return nil, railLayoutError("机排、物料份额与设施数量不匹配")
	}
	facts, err := loadAssemblyFacts()
	if err != nil {
		return nil, err
	}
	result := make([]denseSpatialUnit, 0, pairs)
	for i, supply := range supplies {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		output := outputs[i]
		cell := denseSpatialUnit{entities: slices.Concat(supply.entities, output.entities)}
		for side := range 2 {
			in, out := supply.ports[side].routes[0], output.ports[side].routes[0]
			u, ok := source[in.to]
			if !ok || in.to != out.from || in.edge.FlowKind != "external-input" || out.edge.FlowKind != "target-output" ||
				in.inputRole != recipeInputRole || in.to.line == nil || in.to.quarterTurns != 0 ||
				in.start == nil || in.end == nil || out.start == nil || out.end == nil ||
				in.start != supply.ports[side].endpoint.link || out.end != output.ports[side].endpoint.link {
				return nil, railLayoutError("出入料机排或流量身份不一致")
			}
			delete(source, in.to)
			conf := facts.geometry[in.to.info.MachineType]
			if err := b.condenseDistributorRail(u, conf); err != nil {
				return nil, err
			}
			if side == 0 {
				if err := mirrorDistributorRow(u, conf); err != nil {
					return nil, err
				}
			}
			sign := float64(2*side - 1)
			shift(u.entities, in.start.a.x+sign-in.end.a.x, in.start.a.y-in.end.a.y, 0)
			if side == 0 {
				// 同一出料箱只能移动一次，另一侧必须与首侧计算出的真实间距相容。
				shift(output.entities, 0, out.start.a.y-out.end.a.y, 0)
			}
			if err := joinDistributorPort(in); err != nil {
				return nil, err
			}
			if err := joinDistributorPort(out); err != nil {
				return nil, err
			}
			cell.entities = append(cell.entities, u.entities...)
			cell.rows = append(cell.rows, in.to)
		}
		if err := orientDistributorRails(cell.entities); err != nil {
			return nil, err
		}
		result = append(result, cell)
	}
	b.logistics.Checks = append(b.logistics.Checks, LogisticsCheck{RuleID: "distributor-paired-rails", Status: "passed", Message: fmt.Sprintf("%d 组进出料箱按两面独立地面带接入 %d 个机排，端点均在同层相邻格闭合", pairs, 2*pairs)})
	return result, nil
}
