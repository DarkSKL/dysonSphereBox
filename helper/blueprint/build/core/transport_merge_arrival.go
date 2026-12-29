package build

// 文件职责：在合流前决定哪些前缀仍值得搜索，并复核可提前接入的尾链。
// 使用：整格和侧向入口均以同一裁撤范围计价。边界：只裁尚未铺设的入带，禁止反向覆盖和改变既有合流节点。

import "context"

// mergeApproachSkip 职责：约束合流改接可略过的末端节点数。使用：改接枚举与前缀下界共用。边界：旧合流目标本身另占一个可替换节点。
const mergeApproachSkip = 5

// densePrefixDominated 职责：判断一条实际入口的所有合法接法是否都已超过当前最优成本。
// 使用：普通和侧向入口在整数求路前调用。边界：只在合流可改接时考虑更早的锚点，忽略旧尾、转向和占用等非负成本，平分必须保留。
// 逻辑流：1. 核对完整前缀 => 2. 至多撤回可略过的末段和原目标 => 3. 用每个可保留断点到旧尾的直连代价作下界。
func (env *transportEnvironment) densePrefixDominated(prefix []vector, tail []*placed, paid, best float64) bool {
	if paid <= best || len(tail) < 2 {
		return paid > best
	}
	// 若改接没有裁入前缀，原下界仍然成立。否则实际新链必为保留下来的前缀加一条到更早锚点的实物带段。
	for n := len(prefix) - 1; n >= max(1, len(prefix)-1-mergeApproachSkip); n-- {
		kept := env.transportPathCost(prefix[:n])
		if kept > best {
			continue
		}
		for _, anchor := range tail[:len(tail)-1] {
			if kept+env.transportStepCost(prefix[n-1], anchor.a) <= best {
				return false
			}
		}
	}
	return true
}

// sameMergeSide 职责：判断新支路是否沿既有入段折回。使用：合流点前防止两条取样主路径重合。边界：普通侧接和不同高度的进线仍由公共带实体规则验算。
func (env *transportEnvironment) sameMergeSide(previous, approach, joint vector) bool {
	a := env.densePorts.world(previous).Sub(env.densePorts.world(joint))
	b := env.densePorts.world(approach).Sub(env.densePorts.world(joint))
	projection := a.Dot(b)
	return projection > 0 && projection*projection > .998*a.Dot(a)*b.Dot(b)
}

// shortenOverlappingMerge 职责：沿现有尾链向上游找到第一个可正交接入的带节。
// 使用：仅省去尚未创建的入带前缀。边界：既有尾段保持方向和身份，每次试接重走净空和米制距离检查。
func (env *transportEnvironment) shortenOverlappingMerge(ctx context.Context, source *placed, points []vector, tail []*placed, at int, incoming map[*placed]int) ([]vector, int, bool) {
	if at < 1 || at >= len(tail) || len(points) == 0 || tail[at-1].output != tail[at] {
		return points, at, true
	}
	approach := source.a
	if len(points) > 1 {
		approach = points[len(points)-2]
	}
	if !env.sameMergeSide(tail[at-1].a, approach, tail[at].a) {
		return points, at, true
	}
	maxSkip := min(mergeApproachSkip, len(points)-1)
	for skip := maxSkip; skip >= 0; skip-- {
		prefix := points[:len(points)-1-skip]
		last := source.a
		if len(prefix) > 0 {
			last = prefix[len(prefix)-1]
		}
		for j := at - 1; j >= max(0, at-6); j-- {
			if ctx.Err() != nil {
				return nil, -1, false
			}
			node := tail[j]
			if node == source || incoming[node] >= 3 || last == node.a {
				continue
			}
			if j > 0 && env.sameMergeSide(tail[j-1].a, last, node.a) || node.output != nil && env.sameMergeSide(node.output.a, last, node.a) {
				continue
			}
			if conveyorSkew(last, node.a) > 0 {
				continue
			}
			link := env.densePorts.world(last).Sub(env.densePorts.world(node.a))
			if link.Dot(link) > denseRouteMaximumSpan*denseRouteMaximumSpan {
				continue
			}
			full := make([]vector, len(prefix)+2)
			full[0] = source.a
			copy(full[1:], prefix)
			full[len(full)-1] = node.a
			if env.densePathClear(full, source, node) {
				return full[1:], j, true
			}
		}
	}
	return nil, -1, false
}
