package build

// 文件职责：用路径局部空间桶检查带链自身节点的真实净距，独立核对入口区折角外侧的带段。
// 使用：完整密铺带链提交前的独立复核；边界：只缩小相邻候选，不替代静态盒、端口或既有带节点检查。

import "DysonSphereBox/helper/blueprint/build/placement"

// denseRouteSelfIndex 职责：保存当前路径已检查的世界坐标；使用：避免长路线反复转换球面坐标及全量两两比较；边界：短路径直接扫描，索引只存活于一次完整检查。
type denseRouteSelfIndex struct {
	points []placement.Vector
	cells  map[[3]int][]int
}

// newDenseRouteSelfIndex 职责：按路径规模选择直接扫描或空间桶；使用：开始整链复核时；边界：两种策略采用相同净距阈值。
func newDenseRouteSelfIndex(size int) denseRouteSelfIndex {
	index := denseRouteSelfIndex{points: make([]placement.Vector, 0, size)}
	if size > 16 {
		index.cells = make(map[[3]int][]int)
	}
	return index
}

// addClear 职责：拒绝与已检查节点距离过近的新节点并登记无冲突位置；使用：按原路径顺序调用；边界：宽相位包含净距球覆盖的边界桶，精确距离及容差不变。
func (index *denseRouteSelfIndex) addClear(point placement.Vector) bool {
	near := func(other placement.Vector) bool {
		delta := point.Sub(other)
		return delta.Dot(delta) < denseRouteNodeClearance*denseRouteNodeClearance-1e-9
	}
	if index.cells == nil {
		for _, other := range index.points {
			if near(other) {
				return false
			}
		}
	} else {
		padding := placement.Vector{denseRouteNodeClearance, denseRouteNodeClearance, denseRouteNodeClearance}
		low, high := denseRouteNodeCell(point.Sub(padding)), denseRouteNodeCell(point.Add(padding))
		for x := low[0]; x <= high[0]; x++ {
			for y := low[1]; y <= high[1]; y++ {
				for z := low[2]; z <= high[2]; z++ {
					for _, id := range index.cells[[3]int{x, y, z}] {
						if near(index.points[id]) {
							return false
						}
					}
				}
			}
		}
		cell := denseRouteNodeCell(point)
		index.cells[cell] = append(index.cells[cell], len(index.points))
	}
	index.points = append(index.points, point)
	return true
}

// boundaryLegClear 职责：在候选还可以换路时执行入口区独立带段间的净距规则。
// 使用：记录这条新路径进入厂界的各条边的末点编号，复用刚换算的球面坐标。
// 边界：跳过相邻共端，不豁免短折两侧的实物带段。既有路线由空间索引检查，提交后仍独立重建复核。
func (index *denseRouteSelfIndex) boundaryLegClear(previous []int) bool {
	i := len(index.points) - 1
	if i < 3 || len(previous) == 0 {
		return true
	}
	p, q := index.points[i-1], index.points[i]
	leg := surfaceBeltSpan{ends: [2]placement.Vector{p, q}}
	for j := len(previous) - 1; j >= 0; j-- {
		k := previous[j]
		if k == i-1 {
			continue
		}
		r, s := index.points[k-1], index.points[k]
		// 两段都已通过长度上限，若末点相距超过两段全长及净距，则必然分离。
		const span = 2*denseRouteMaximumSpan + .46
		d := q.Sub(s)
		if d.Dot(d) > span*span {
			continue
		}
		if surfaceSpanDistanceSquared(leg, surfaceBeltSpan{ends: [2]placement.Vector{r, s}}) < .46*.46-1e-6 {
			return false
		}
	}
	return true
}
