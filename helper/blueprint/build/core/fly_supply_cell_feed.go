package build

// 文件职责：为配送箱的分数坐标、分支切线及低层机器入口试装有限局部短带。
// 使用：独占消费轨不能直接同高对接时；边界：所有移动只作用于整个实体块，失败恢复原坐标。

import (
	"context"
	"math"
)

// tryFlyCellFeed 职责：从箱口切线沿有限步长尝试接入真实低轨；使用：双侧及梳状端口的局部单元。
// 边界：只保留通过箱侧实体、机器原型、带长及真实方向规则的完整接线。
func (b *builder) tryFlyCellFeed(ctx context.Context, fixed, moving denseSpatialUnit, route *transportRoute, before *placed, turnsFromAlignment []int, gaps []float64) (denseSpatialUnit, bool, error) {
	source, target := route.start, route.end
	if before == nil || source == nil || target == nil || source.output != nil ||
		target.output == nil || len(route.path) == 0 || route.path[len(route.path)-1] != source {
		return fixed, false, nil
	}
	first, firstOK := consumptionHeading(vector{x: before.a.x, y: before.a.y}, vector{x: source.a.x, y: source.a.y})
	last, lastOK := consumptionHeading(vector{x: target.a.x, y: target.a.y}, vector{x: target.output.a.x, y: target.output.a.y})
	if !firstOK || !lastOK || math.Abs(source.a.z-target.a.z) > 3 {
		return fixed, false, nil
	}
	shape, err := b.denseSpatialContour(ctx, fixed, 0)
	if err != nil {
		return fixed, false, err
	}
	pack := &packingIndex{cells: map[[3]int][]int{}}
	pack.register(shape, 0, 0)
	local := &builder{all: moving.entities}
	original := local.rememberNeighborPlacement([]denseSpatialUnit{moving})
	committed := false
	defer func() {
		if !committed {
			original.restore(local)
		}
	}()
	var align int
	for denseRotateVector(last, align) != first {
		align++
	}
	side := denseRotateVector(first, 1)
	for _, extra := range turnsFromAlignment {
		if err := ctx.Err(); err != nil {
			return fixed, false, err
		}
		original.restore(local)
		turns := (align + extra) % 4
		rotatePlacedQuarter(moving.entities, turns)
		rotated := local.rememberNeighborPlacement([]denseSpatialUnit{moving})
		shape, err := b.denseSpatialContour(ctx, moving, turns)
		if err != nil {
			return fixed, false, err
		}
		into := denseRotateVector(last, turns)
		for _, shiftY := range []float64{0, 2, -2, 4, -4, 6, -6} {
			for _, gap := range gaps {
				if err := ctx.Err(); err != nil {
					return fixed, false, err
				}
				x := source.a.x + first.x*gap + side.x*shiftY - target.a.x
				y := source.a.y + first.y*gap + side.y*shiftY - target.a.y
				if !pack.fits(ctx, shape, x, y) {
					continue
				}
				shift(moving.entities, x, y, 0)
				points := sampleFlyCellFeed(source.a, target.a, first, into)
				if len(points) > 0 {
					nodes := append(append([]*placed(nil), fixed.entities...), moving.entities...)
					probe := &builder{all: nodes, models: b.models, setting: b.setting, policy: b.policy, generationCtx: ctx}
					index, err := probe.newDenseRoutePortIndex(ctx)
					if err != nil {
						return fixed, false, err
					}
					env := transportEnvironment{disableVerticalBelts: b.setting.DisableVerticalBelts, densePorts: index}
					if env.densePathClear(points, source, target) {
						committed = true
						return b.commitJoinedRows(fixed, moving, route, turns, nodes, points), true, nil
					}
				}
				rotated.restore(local)
			}
		}
	}
	return fixed, false, nil
}

// sampleFlyCellFeed 职责：用真实出入切线和最短正交折线试装箱侧接线。
// 使用：同轴保持原取样；错轴先顺出箱方向走，末端会反走时先横移。
// 边界：固定两端各一格切线，按累计平面行程分配高差；实际坡度和净距仍由 densePathClear 逐边核验。
func sampleFlyCellFeed(start, end, first, into vector) []vector {
	near := vector{start.x + first.x, start.y + first.y, start.z}
	far := vector{end.x - into.x, end.y - into.y, end.z}
	dx, dy := math.Abs(far.x-near.x), math.Abs(far.y-near.y)
	horizontal := math.Hypot(dx, dy)
	if horizontal < math.Abs(far.z-near.z)*1.25 || horizontal < .5 {
		return nil
	}
	points := []vector{start, near}
	if dx < conveyorMotionEpsilon || dy < conveyorMotionEpsilon {
		meters := denseRouteLength([]vector{near, far})
		points = neighborhoodSubdivide(points, near, far, max(1, int(math.Ceil(meters/1.35))))
	} else {
		bend, other := vector{x: far.x, y: near.y}, vector{x: near.x, y: far.y}
		if first.y != 0 {
			bend, other = other, bend
		}
		if !transportShortcutForward(bend, far, end) {
			bend = other
		}
		run := math.Abs(bend.x-near.x) + math.Abs(bend.y-near.y)
		bend.z = near.z + (far.z-near.z)*(run/(dx+dy))
		// 沿用街道直轨的跨度余量，按两条轴段分别等分，拐点恰好保留一次。
		for _, next := range [...]vector{bend, far} {
			prev := points[len(points)-1]
			meters := denseRouteLength([]vector{prev, next})
			points = neighborhoodSubdivide(points, prev, next, max(1, int(math.Ceil(meters/(denseRouteMaximumSpan-.045)))))
		}
	}
	points = append(points, end)
	if !hubStreetRailTurns(points) {
		return nil
	}
	return points
}

// mergeFlySupplyCellFeed 职责：把同一箱单元内第二条供给份额接入已落位的真实短带。
// 使用：已提交首路且计划核对同物料总量之后；边界：局部寻路范围封闭，失败保留该精确份额供全厂接线。
func (b *builder) mergeFlySupplyCellFeed(ctx context.Context, unit *denseSpatialUnit, route *transportRoute, tail []*placed) (bool, error) {
	source := route.start
	if source.output != nil || len(route.path) == 0 || route.path[len(route.path)-1] != source || route.routingEntry != nil {
		return false, nil
	}
	probe := &builder{all: unit.entities, models: b.models, setting: b.setting, policy: b.policy, generationCtx: ctx}
	index, err := probe.newDenseRoutePortIndex(ctx)
	if err != nil {
		return false, err
	}
	blocked, err := denseTransportObstacles(ctx, unit.entities)
	if err != nil {
		return false, err
	}
	incoming := map[*placed]int{}
	for _, entity := range unit.entities {
		if entity.output != nil {
			incoming[entity.output]++
		}
		if surfaceIsBelt(entity.record.ItemID) {
			index.blockNode(blocked, entity.a)
		}
	}
	low, high := bounds(unit.entities)
	env := transportEnvironment{disableVerticalBelts: b.setting.DisableVerticalBelts,
		densePorts: index, blocked: blocked, reserved: map[vector]map[*placed]bool{},
		minimum: vector{math.Floor(low.x) - 2, math.Floor(low.y) - 2, 0},
		maximum: vector{math.Ceil(high.x) + 2, math.Ceil(high.y) + 2, math.Max(max(source.a.z, route.end.a.z)+1, 2)},
		cache:   map[transportPathCacheKey][]vector{},
	}
	direction := index.outward(source, vector{x: -1}, true)
	points, merge, _, _, _ := env.findDenseTransportPath(ctx, route, tail, incoming, direction)
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if len(points) == 0 || merge < 0 || len(b.all)+len(points)-1 > generationBuildingBudget(ctx) {
		return false, nil
	}
	owner := b.owner
	b.owner = -1
	nodes := b.byPath(points[:len(points)-1])
	b.owner = owner
	last := source
	if len(nodes) > 0 {
		connect(source, nodes[0])
		last = nodes[len(nodes)-1]
	}
	connect(last, tail[merge])
	unit.entities = append(unit.entities, nodes...)
	route.path = append(append(route.path, nodes...), tail[merge:]...)
	route.placedJoin = true
	return true, nil
}
