package planet

// 文件职责：补接密集工区内的固定电网。
// 使用：常规绕行和现有电杆直连均失败时，复用同一轮已通过避障的路径。
// 边界：只能从一条可达父链接入，不能把两条尚未施工的备选路径当成同时带电。

import (
	"context"
	"fmt"
	"math"

	"DysonSphereBox/helper/industryplan/search"
)

// wireMiss 保留本轮落点和父链。补接结束后只把距离写入退件，不跨工地复用。
type wireMiss struct {
	gap     float64
	entries []wireEntry
}

// Error 保留原搜索的距离诊断。
func (m *wireMiss) Error() string {
	return fmt.Sprintf("绕行后仍差 %.2f 游戏米的连接或覆盖", m.gap)
}

// wirePath 还原从带电网到选中落点的新增电杆，不重复施工起点。
func wirePath(entries []wireEntry, i int) []powerNode {
	path := make([]powerNode, entries[i].depth)
	for j := len(path) - 1; j >= 0; j-- {
		path[j] = entries[i].node
		i = entries[i].parent
	}
	return path
}

// wirePathClear 核对新杆与此前候选杆的间距。当前连接点的距离由调用处同时核对上下界。
func wirePathClear(entries []wireEntry, parent int, node powerNode) bool {
	for i := parent; i >= 0; i = entries[i].parent {
		if powerGridDistanceSquared(node.point, entries[i].node.point) < 3.55*3.55 {
			return false
		}
	}
	return true
}

// bridge 先查固定分量的其它终点能否接上已有候选，再沿终点附近的吸附格补查一杆。
// 原搜索只从靠近首个终点的节点出发，换端接电时须重新包括整张已带电网络。
func (m *wireMiss) bridge(ctx context.Context, network, component []powerNode, reach, cover float64, available func(Position) bool) ([]powerNode, error) {
	if err := search.Checkpoint(ctx); err != nil {
		return nil, err
	}
	entries := m.entries
	for _, node := range network {
		entries = append(entries, wireEntry{node: node, parent: -1})
	}
	cells := make(map[uint32][]int)
	longest := reach
	for i, entry := range entries {
		if i%1024 == 0 {
			if err := search.Checkpoint(ctx); err != nil {
				return nil, err
			}
		}
		p := entry.node.point
		key := obstacleCellKey(obstacleCell(p[0]), obstacleCell(p[1]), obstacleCell(p[2]))
		cells[key] = append(cells[key], i)
		longest = max(longest, entry.node.connect)
	}
	// 体素取整只用于找附近的父链。实际两端的连线与最小间距均沿用原单精度判据。
	parent := func(node powerNode, adding bool) int {
		p := node.point
		r := math.Floor(max(node.connect, longest)) + 1
		best := -1
		for x := obstacleCell(p[0] - r); x <= obstacleCell(p[0]+r); x++ {
			for y := obstacleCell(p[1] - r); y <= obstacleCell(p[1]+r); y++ {
				for z := obstacleCell(p[2] - r); z <= obstacleCell(p[2]+r); z++ {
					for _, i := range cells[obstacleCellKey(x, y, z)] {
						e := entries[i]
						if best >= 0 && entries[best].depth <= e.depth {
							continue
						}
						radius := float32(max(node.connect, e.node.connect))
						d := powerGridDistanceSquared(p, e.node.point)
						if d > radius*radius || adding && d < 3.55*3.55 {
							continue
						}
						if adding && !wirePathClear(entries, e.parent, node) {
							continue
						}
						best = i
						if e.depth == 0 {
							return best
						}
					}
				}
			}
		}
		return best
	}
	for _, end := range component {
		if err := search.Checkpoint(ctx); err != nil {
			return nil, err
		}
		if i := parent(end, false); i >= 0 {
			return wirePath(entries, i), nil
		}
	}
	var seen wireVisits
	for _, end := range component {
		// 按球面弦长反查纬格和每行经格范围。外扩一格只为包含吸附与接缝边界。
		radius := max(reach, end.connect)
		rowSpan := int(math.Ceil(2*math.Asin(radius/400)/float64(wireLatitudeStep))) + 1
		_, center, _ := snapWirePoint(end.point)
		lon := math.Atan2(end.point[0], -end.point[2])
		for row := max(-wireLastRow, center-rowSpan); row <= min(wireLastRow, center+rowSpan); row++ {
			if err := search.Checkpoint(ctx); err != nil {
				return nil, err
			}
			info := wireRows[row+wireLastRow]
			lat := float64(float32(row) * float32(wireLatitudeStep))
			parallel := math.Sqrt(max(0, math.Cos(lat)*math.Cos(end.position.Latitude)))
			span := int(math.Ceil(2*math.Asin(min(1, radius/(400*parallel)))/info.step)) + 1
			mid := int(math.Round(lon / info.step))
			for col := mid - span; col <= mid+span; col++ {
				column := col
				if column < -info.lastColumn {
					column += 2 * info.lastColumn
				} else if column > info.lastColumn {
					column -= 2 * info.lastColumn
				}
				word, bit := seen.cell(row, column)
				if word == nil || *word&bit != 0 {
					continue
				}
				p := Position{Latitude: lat, Longitude: float64(column) * info.step}
				node := powerNode{p, powerGridPoint(p), reach, cover}
				d := powerGridDistanceSquared(node.point, end.point)
				if d < 3.55*3.55 || d > float32(radius)*float32(radius) {
					continue
				}
				*word |= bit
				if !available(p) {
					continue
				}
				if i := parent(node, true); i >= 0 {
					if err := search.Checkpoint(ctx); err != nil {
						return nil, err
					}
					return append(wirePath(entries, i), node), nil
				}
			}
		}
	}
	return nil, ctx.Err()
}
