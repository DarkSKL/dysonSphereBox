package build

// 文件职责：把玩家接线口到首个实际取放点的距离及动作单独度量。
// 使用：成品筛选时给能够直接延伸、无需回绕的接入口更高优先级。
// 边界：仅统计物理带端，塔槽、箱体、跨区和汇流以后的共享主线不作厂外接线惩罚。

import (
	"context"
	"math"
)

// measureAccess 职责：从一个可延伸的物理端点向厂内追到首个必需宿主。使用：入口顺流，出口逆流，折线代价与方向无关。边界：同一带头关联多条计划边时只计一次，水平净移不惩罚沿路直进或一次必要的转向。
func (g conveyorGraph) measureAccess(ctx context.Context, ports []BoundaryPort, m *LayoutMetrics) error {
	done := ctx.Done()
	var extra float64
	var action conveyorMotion
	for k := range ports {
		if k&127 == 0 && generationCancelled(done) {
			return ctx.Err()
		}
		port := &ports[k]
		i := port.BuildingIndex
		if i < 0 || i >= len(g.nodes) || !surfaceIsBelt(g.records[i].ItemID) || g.nodes[i].measured {
			continue
		}
		inward := port.Kind == "external-input"
		if !inward && port.Kind != "target-output" && port.Kind != "leftover" || inward && g.nodes[i].previous != 0 || !inward && g.next(i) >= 0 {
			continue
		}
		g.nodes[i].measured = true
		var bearing conveyorBearing
		from := conveyorPoint(&g.records[i])
		p := from
		distance := 0.
		for steps := 0; !g.nodes[i].serviced && g.nodes[i].previous >= 0; steps++ {
			if steps&255 == 255 && generationCancelled(done) {
				return ctx.Err()
			}
			j := int(g.nodes[i].previous) - 1
			if inward {
				j = g.next(i)
			}
			if j < 0 {
				break
			}
			q := conveyorPoint(&g.records[j])
			distance += math.Abs(q.x-p.x) + math.Abs(q.y-p.y)
			bearing.advance(p, q, &action)
			p, i = q, j
		}
		extra += max(0, distance-math.Abs(p.x-from.x)-math.Abs(p.y-from.y))
	}
	m.BeltAccessDetourGrid = math.Round(extra*10000) / 10000
	m.BeltAccessTurns = action.Turns
	m.conveyorEffort += 2*m.BeltAccessDetourGrid + 2*action.penalty()
	return nil
}
