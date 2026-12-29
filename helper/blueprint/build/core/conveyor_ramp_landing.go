package build

// 文件职责：在落坡点与另一条实物带内部重合时，比较避让与原来的两条接线。
// 使用：在提交占位之前，只为发生接触的主路比较一次。边界：首末锚点、原带尾、交付量、实物几何与选区不变。
import "context"

// alternateGradeLanding 职责：在同一对端口间寻找无坡端接触的可选路径。
// 使用：有完整解之后，仅排除发生独立坡道接触的格边。边界：原链完整保留，备选不允许增加总价、窄回转或转移穿线。
func (env *transportEnvironment) alternateGradeLanding(ctx context.Context, route *transportRoute, tail []*placed, incoming map[*placed]int, preferred vector, points []vector, anchor int) ([]vector, int, int, int) {
	c := env.densePorts.crossings
	origin := route.transportSource()
	endpoint := route.end
	if anchor >= 0 {
		endpoint = tail[anchor]
	}
	prev := origin.a
	hit := false
	for _, q := range points {
		if c.spanCost(prev, q, true) >= gradeExchange {
			hit = true
			break
		}
		prev = q
	}
	if !hit || ctx.Err() != nil {
		return nil, 0, 0, 0
	}
	c.avoidRampEnd = true
	defer func() { c.avoidRampEnd = false }()
	next, idx, steps, peak, calls := env.findDenseTransportPath(ctx, route, tail, incoming, preferred)
	if len(next) == 0 || idx != anchor || len(next) > len(points)+8 || ctx.Err() != nil {
		return nil, steps, peak, calls
	}
	oldPath := append([]vector{origin.a}, points...)
	altPath := append([]vector{origin.a}, next...)
	intent := env.conveyorEndpoints(origin, endpoint, nil)
	better := env.transportPathCost(altPath)+intent.complete(altPath, -1) <= env.transportPathCost(oldPath)+intent.complete(oldPath, -1)
	before, after := measureConveyorMotion(oldPath), measureConveyorMotion(altPath)
	better = better && after.NarrowReturns <= before.NarrowReturns && after.Reversals <= before.Reversals
	if better && c.cost(altPath) < conveyorCrossCost && conveyorSimplePath(altPath) && env.densePathClear(altPath, origin, endpoint) {
		return next, steps, peak, calls
	}
	return nil, steps, peak, calls
}
