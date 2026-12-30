package build

// 文件职责：按实际可能碰撞拆分分拣器端点约束，避免无关设备参与指数回溯。
// 使用：原生端点合法域建立后；边界：保持原OBB规则和20000次赋值预算，不提交不完整解。

import (
	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/placement"
	"context"
	"fmt"
	"math"
	"sort"
	"time"
)

// nativeInserterConflictEdge 职责：缓存两个合法域之间的真实碰撞组合；使用：组件求解；边界：位图只描述已经执行过的OBB检查。
type nativeInserterConflictEdge struct {
	left, right, width        int
	leftClasses, rightClasses []int
	bits                      []uint64
}

// clashes 职责：按查询方向读取候选碰撞位；使用：赋值和前向检查；边界：候选编号来自同一不可变域。
func (edge *nativeInserterConflictEdge) clashes(domain, choice, otherChoice int) bool {
	if domain != edge.left {
		choice, otherChoice = otherChoice, choice
	}
	slot := edge.leftClasses[choice]*edge.width + edge.rightClasses[otherChoice]
	return edge.bits[slot>>6]&(uint64(1)<<uint(slot&63)) != 0
}

// nativeInserterConflictGraph 职责：用空间桶和原OBB检查建立稀疏约束图；使用：只把真正可能冲突的臂关联；边界：不以包络重叠代替精确冲突。
func nativeInserterConflictGraph(ctx context.Context, domains []nativeInserterDomain) ([][]*nativeInserterConflictEdge, error) {
	graph := make([][]*nativeInserterConflictEdge, len(domains))
	envelopes := make([]packingShape, len(domains))
	cells := map[[3]int][]int{}
	geometries := make([]nativeInserterGeometrySet, len(domains))
	// 只有包络相遇的域才编号，临时表不随已处理的分拣器数量增长。
	steps := make(map[nativeInserterGeometryStep]int)
	groups := make(map[int]int)
	marks := make([]int, len(domains))
	neighbors := make([]int, 0)
	progress := newNativeInserterProgress(ctx, "native-inserter-conflicts", "正在检查分拣器候选冲突", len(domains))
	for i, domain := range domains {
		progress.report(i, false)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		shape := packingShape{low: placement.Vector{math.Inf(1), math.Inf(1), math.Inf(1)}, high: placement.Vector{math.Inf(-1), math.Inf(-1), math.Inf(-1)}}
		present := false
		for _, choice := range domain.choices {
			for _, box := range choice.boxes {
				present = true
				low, high := box.Geometry.Bounds()
				for axis := 0; axis < 3; axis++ {
					shape.low[axis] = math.Min(shape.low[axis], low[axis]-1e-6)
					shape.high[axis] = math.Max(shape.high[axis], high[axis]+1e-6)
				}
			}
		}
		if !present {
			continue
		}
		envelopes[i] = shape
		neighbors = neighbors[:0]
		packingShapeCells(shape, func(cell [3]int) bool {
			for _, j := range cells[cell] {
				if marks[j] != i+1 {
					marks[j] = i + 1
					neighbors = append(neighbors, j)
				}
			}
			return true
		})
		sort.Ints(neighbors)
		for _, j := range neighbors {
			separated := false
			for axis := 0; axis < 3; axis++ {
				if shape.high[axis] < envelopes[j].low[axis] || envelopes[j].high[axis] < shape.low[axis] {
					separated = true
					break
				}
			}
			if separated {
				continue
			}
			other := domains[j]
			leftGeometry, rightGeometry := &geometries[i], &geometries[j]
			if leftGeometry.choices == nil {
				*leftGeometry = nativeInserterGeometries(domain, steps, groups)
			}
			if rightGeometry.choices == nil {
				*rightGeometry = nativeInserterGeometries(other, steps, groups)
			}
			// 同一有序盒序列的所有端点共用一个碰撞位。域和候选各自保留，分组编号按首见顺序递增。
			var edge *nativeInserterConflictEdge
			next := 0
			for _, leftID := range leftGeometry.choices {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				progress.report(i, false)
				if leftID < next {
					continue
				}
				next++
				for rightID, boxes := range rightGeometry.boxes {
					if !nativeInserterGeometryConflict(leftGeometry.boxes[leftID], boxes) {
						continue
					}
					if edge == nil {
						width := len(rightGeometry.boxes)
						edge = &nativeInserterConflictEdge{
							left: i, right: j, width: width,
							leftClasses: leftGeometry.choices, rightClasses: rightGeometry.choices,
							bits: make([]uint64, (len(leftGeometry.boxes)*width+63)/64),
						}
					}
					slot := leftID*edge.width + rightID
					edge.bits[slot>>6] |= uint64(1) << uint(slot&63)
				}
			}
			if edge != nil {
				graph[i] = append(graph[i], edge)
				graph[j] = append(graph[j], edge)
			}
		}
		packingShapeCells(shape, func(cell [3]int) bool { cells[cell] = append(cells[cell], i); return true })
	}
	progress.report(len(domains), true)
	return graph, nil
}

// nativeInserterPreferredFits 职责：按求解器首选组合的实际动态盒验证整组无冲突。
// 使用：首选端点试验与完整约束求解。边界：仅同一根臂可忽略自相交，缺少可建端点、取消等错误保持原行为。
func nativeInserterPreferredFits(ctx context.Context, domains []nativeInserterDomain) (bool, error) {
	// 首选组合已无冲突时不必构造备选约束图；空间索引仍执行同一OBB检查。
	if err := ctx.Err(); err != nil {
		return false, err
	}
	preferred := []placement.OwnedBox{}
	for index, domain := range domains {
		if len(domain.choices) == 0 {
			return false, &blueprint.Error{Code: "GEN_E_COLLISION", Message: "原生分拣器缺少合法端点候选"}
		}
		for _, box := range domain.choices[0].boxes {
			box.Owner = index
			preferred = append(preferred, box)
		}
	}
	left, _, err := placement.FirstConflict(ctx, preferred)
	if err != nil {
		return false, err
	}
	return left < 0, nil
}

// solveNativeInserterDomains 职责：分组件执行带前向检查的有限回溯；使用：保留最小改动候选优先顺序；边界：所有组件共享原20000次预算，任一无解则整体失败。
func solveNativeInserterDomains(ctx context.Context, records []blueprint.Building, domains []nativeInserterDomain) ([]int, error) {
	fits, err := nativeInserterPreferredFits(ctx, domains)
	if err != nil {
		return nil, err
	}
	if fits {
		return make([]int, len(domains)), nil
	}
	if selected, err := orderedNativeInserters(ctx, domains); err != nil || selected != nil {
		return selected, err
	}
	return solveNativeInserterGraph(ctx, records, domains)
}

// solveNativeInserterGraph 职责：建立全部必要约束并按连通分量回溯。
// 使用：首选冲突且顺排未能直接给出完整赋值。边界：始终读取未经试排改动的完整域，保持原搜索次序与总预算。
func solveNativeInserterGraph(ctx context.Context, records []blueprint.Building, domains []nativeInserterDomain) ([]int, error) {
	graph, err := nativeInserterConflictGraph(ctx, domains)
	if err != nil {
		return nil, err
	}
	selected := make([]int, len(domains))
	for i := range selected {
		selected[i] = -1
	}
	visited := make([]bool, len(domains))
	nodes := 0
	searchProgress := newNativeInserterProgress(ctx, "native-inserter-search", "正在选择无碰撞分拣器端点", len(domains))
	completed := 0
	otherOf := func(edge *nativeInserterConflictEdge, domain int) int {
		if edge.left == domain {
			return edge.right
		}
		return edge.left
	}
	compatible := func(domain, choice int) bool {
		for _, edge := range graph[domain] {
			other := otherOf(edge, domain)
			if selected[other] >= 0 && edge.clashes(domain, choice, selected[other]) {
				return false
			}
		}
		return true
	}
	for start := range domains {
		searchProgress.report(completed, false)
		if visited[start] {
			continue
		}
		component := []int{start}
		visited[start] = true
		for at := 0; at < len(component); at++ {
			for _, edge := range graph[component[at]] {
				other := otherOf(edge, component[at])
				if !visited[other] {
					visited[other] = true
					component = append(component, other)
				}
			}
		}
		sort.Ints(component)
		if len(component) == 1 && len(domains[start].choices) > 0 {
			selected[start] = 0
			completed++
			continue
		}
		var search func(int) bool
		search = func(depth int) bool {
			if depth == len(component) {
				return true
			}
			if ctx.Err() != nil || nodes >= nativeInserterAssignmentLimit {
				return false
			}
			domain := component[depth]
			for choice := range domains[domain].choices {
				if ctx.Err() != nil || nodes >= nativeInserterAssignmentLimit {
					return false
				}
				nodes++
				searchProgress.report(completed, false)
				if !compatible(domain, choice) {
					continue
				}
				selected[domain] = choice
				forward := true
				for _, edge := range graph[domain] {
					other := otherOf(edge, domain)
					if selected[other] >= 0 {
						continue
					}
					possible := false
					for candidate := range domains[other].choices {
						if compatible(other, candidate) {
							possible = true
							break
						}
					}
					if !possible {
						forward = false
						break
					}
				}
				if forward && search(depth+1) {
					return true
				}
				selected[domain] = -1
				if nodes >= nativeInserterAssignmentLimit || ctx.Err() != nil {
					return false
				}
			}
			return false
		}
		if !search(0) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			detail := ""
			for position, index := range component {
				if position >= 8 {
					detail += fmt.Sprintf(" 等%d个域", len(component))
					break
				}
				if len(domains[index].choices) > 0 {
					r := records[domains[index].index]
					detail += fmt.Sprintf(" %d(%d:%d→%d:%d)", domains[index].index, r.InputObjIdx, r.InputFromSlot, r.OutputObjIdx, r.OutputToSlot)
				}
			}
			return nil, &blueprint.Error{Code: "GEN_E_COLLISION", Message: fmt.Sprintf("原生分拣器%d个关联端点域在%d次赋值内没有完整无碰撞组合：%s", len(component), nodes, detail)}
		}
		completed += len(component)
	}
	searchProgress.report(len(domains), true)
	return selected, nil
}

// nativeInserterProgress 职责：节流真实已处理域计数；使用：端点构图与搜索；边界：同步通知，不估算整体百分比、不发布尚未完成的域。
type nativeInserterProgress struct {
	ctx            context.Context
	stage, message string
	total          int
	next           time.Time
}

// newNativeInserterProgress 职责：在实际入口发布零完成计数；使用：局部计算阶段；边界：取消后的通知由 reportProgress 统一抑制。
func newNativeInserterProgress(ctx context.Context, stage, message string, total int) nativeInserterProgress {
	reportProgress(ctx, stage, message, 0, total)
	return nativeInserterProgress{ctx: ctx, stage: stage, message: message, total: total, next: time.Now().Add(250 * time.Millisecond)}
}

// report 职责：至多每250毫秒发布当前已处理域数并允许强制收尾；使用：热点循环；边界：current 必须来自实际循环位置，不把预算当完成量。
func (progress *nativeInserterProgress) report(current int, force bool) {
	if !force && time.Now().Before(progress.next) {
		return
	}
	reportProgress(progress.ctx, progress.stage, progress.message, current, progress.total)
	progress.next = time.Now().Add(250 * time.Millisecond)
}
