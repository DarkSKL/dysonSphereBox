package build

// 文件职责：在最终有向带链上一次统计偏轴边和延伸段。
// 使用：与来向、取放口、合流共用实体索引，不按工艺线重复扫描。边界：每条厂区内的物理边只处理一次，纯升降、分拣器和跨区接线不参与。

import "math"

// diagonalRun 职责：保持同向偏轴段的起始方向和累计投影长度。使用：仅在一条物理链内复用。边界：合流处由调用方切断，避免逐段偏转累计成弧后仍记作直线。
type diagonalRun struct {
	first  vector
	index  int
	length float64
}

// continues 职责：以首边为基准判断方向差是否在五度以内。使用：有向水平投影。边界：反向不合并，无需开方和反三角函数。
func (r *diagonalRun) continues(step vector) bool {
	a := r.first
	dot := a.x*step.x + a.y*step.y
	return dot > 0 && math.Abs(a.x*step.y-a.y*step.x) <= dot*math.Tan(5*math.Pi/180)
}

// measure 职责：统计轴线偏移、最长起点和至少两格的同向斜段数量。使用：带链复核与走线成本。边界：跨过阈值只计一次，等长保留遍历中先出现的起点，浮点误差容许万分之一格。
func (r *diagonalRun) measure(a, b vector, index int, m *LayoutMetrics) {
	bias := conveyorSkew(a, b)
	if bias == 0 {
		r.length = 0
		return
	}
	d := vector{x: b.x - a.x, y: b.y - a.y}
	span := math.Hypot(d.x, d.y)
	if span <= 1e-4 {
		r.length = 0
		return
	}
	if r.length == 0 || !r.continues(d) {
		r.first, r.index, r.length = d, index, 0
	}
	const corridor = 2 - 1e-4
	if r.length < corridor && r.length+span >= corridor {
		m.BeltDiagonalRuns++
	}
	r.length += span
	if r.length > m.BeltDiagonalLongest {
		m.BeltDiagonalIndex, m.BeltDiagonalLongest = r.index, r.length
	}
	m.BeltDiagonalEdges++
	m.BeltDiagonalGrid += span
	m.conveyorEffort += 2 * bias
}
