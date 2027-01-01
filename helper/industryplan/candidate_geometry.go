package industryplan

import "sort"

// candidateGeometry 保存同一求解中固定星表的近邻顺序，不缓存物流状态、矿源或分工结果。
type candidateGeometry struct {
	ids       []int64
	positions [][3]float64
	index     map[int64]int
	nearest   [][]int64
}

// geometryFor 只在有序星表和坐标完全相同时复用。单星和过滤后的候选各保留自己的同距顺序。
func (f *fuelQuantifier) geometryFor(ids []int64, planets map[int64]Planet) *candidateGeometry {
	const scopes, maxBodies = 4, 512
	if len(ids) < 2 || len(ids) > maxBodies {
		return nil
	}
	for _, g := range f.geometry {
		if g == nil || len(ids) != len(g.ids) {
			continue
		}
		matches := true
		for i, id := range ids {
			if g.ids[i] != id || g.positions[i] != planets[id].Position {
				matches = false
				break
			}
		}
		if matches {
			return g
		}
	}
	g := &candidateGeometry{ids: append([]int64(nil), ids...), positions: make([][3]float64, len(ids)),
		index: make(map[int64]int, len(ids)), nearest: make([][]int64, len(ids))}
	for i, id := range ids {
		g.index[id], g.positions[i] = i, planets[id].Position
	}
	if len(f.geometry) == scopes {
		copy(f.geometry, f.geometry[1:])
		f.geometry = f.geometry[:scopes-1]
	}
	f.geometry = append(f.geometry, g)
	return g
}

// orderFor 保留星表原序的平局顺序，返回的切片仅供读取。
func (g *candidateGeometry) orderFor(id int64) []int64 {
	i, ok := g.index[id]
	if !ok {
		return nil
	}
	if order := g.nearest[i]; order != nil {
		return order
	}
	type neighbor struct {
		id   int64
		dist float64
	}
	to := Planet{Position: g.positions[i]}
	ranked := make([]neighbor, len(g.ids))
	for j, from := range g.positions {
		ranked[j] = neighbor{g.ids[j], distance(Planet{Position: from}, to)}
	}
	sort.SliceStable(ranked, func(a, b int) bool { return ranked[a].dist < ranked[b].dist })
	order := make([]int64, len(ranked))
	for j, from := range ranked {
		order[j] = from.id
	}
	g.nearest[i] = order
	return order
}
