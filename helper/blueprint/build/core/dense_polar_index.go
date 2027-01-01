package build

// 文件职责：按世界坐标缩小极区装箱的碰撞候选集合。
// 使用：每次单元装箱独立创建；边界：宽相位只增选邻近对象，实际冲突仍由原有盒、距离与塔距规则决定。

import (
	"math"

	"DysonSphereBox/helper/blueprint/build/placement"
)

// polarSpatialCellSize 职责：定义世界坐标空间桶边长；使用：装箱宽相位；边界：不是碰撞距离或建筑间距。
const polarSpatialCellSize = 8.

// polarBounds 保留原始世界坐标的闭合包围盒。组包围盒与单件使用相同的严格分离条件，接触边界仍进入原判定。
type polarBounds [2]placement.Vector

func (bounds *polarBounds) separated(low, high *placement.Vector) bool {
	return high[0] < bounds[0][0] || low[0] > bounds[1][0] || high[1] < bounds[0][1] || low[1] > bounds[1][1] || high[2] < bounds[0][2] || low[2] > bounds[1][2]
}

// polarSpatialIndex 职责：保存实际几何包围盒覆盖的桶及查询标记；使用：单个候选内增量登记；边界：只追加，不在候选或协程之间共享。
type polarSpatialIndex struct {
	spatial worldSpatialIndex
	// extent 按已提交实体的精确端点增量扩展，连续旋转试摆时先排除整组之外的查询。
	extent polarBounds
	// bounds 职责：保存已登记对象的世界包围盒；使用：桶命中后排除不相交对象；边界：只用于宽相位，不能代替精确碰撞。
	bounds []polarBounds
}

// add 职责：登记新对象并保留原集合下标；使用：单元确认落位之后；边界：登记顺序须与对应几何数组一致。
func (index *polarSpatialIndex) add(low, high placement.Vector) {
	id := len(index.bounds)
	if id == 0 {
		index.extent = polarBounds{low, high}
	} else {
		for axis := range low {
			index.extent[0][axis] = min(index.extent[0][axis], low[axis])
			index.extent[1][axis] = max(index.extent[1][axis], high[axis])
		}
	}
	index.bounds = append(index.bounds, polarBounds{low, high})
	index.spatial.add(worldSpatialBounds(low, high, polarSpatialCellSize), id)
}

// any 职责：仅对宽相位命中的唯一对象执行原精确判定；使用：盒、节点和臂查询；边界：保留毫米外扩和包围盒过滤，不放宽精确距离阈值。
func (index *polarSpatialIndex) any(low, high placement.Vector, conflict func(int) bool) bool {
	if len(index.bounds) == 0 {
		return false
	}
	margin := placement.Vector{.001, .001, .001}
	low, high = low.Sub(margin), high.Add(margin)
	if index.extent.separated(&low, &high) {
		return false
	}
	return index.spatial.any(worldSpatialBounds(low, high, polarSpatialCellSize), func(id int) bool {
		if index.bounds[id].separated(&low, &high) {
			return false
		}
		return conflict(id)
	})
}

// polarSpanBounds 职责：求线段及指定距离邻域的世界包围盒；使用：分拣器宽相位；边界：距离本身仍用既有线段最短距离计算。
func polarSpanBounds(span surfaceBeltSpan, radius float64) (placement.Vector, placement.Vector) {
	var low, high placement.Vector
	for axis := range low {
		low[axis] = math.Min(span.ends[0][axis], span.ends[1][axis]) - radius
		high[axis] = math.Max(span.ends[0][axis], span.ends[1][axis]) + radius
	}
	return low, high
}

// polarPointBoxDistance 职责：计算点到正交盒的距离平方；使用：替代两端相同的线段查询；边界：与原线段距离的退化情形一致，不改变盒尺寸。
func polarPointBoxDistance(box placement.Box, point placement.Vector) float64 {
	delta := point.Sub(box.Center)
	distance := 0.
	for axis := 0; axis < 3; axis++ {
		gap := math.Max(0, math.Abs(delta.Dot(box.Axes[axis]))-box.HalfSize[axis])
		distance += gap * gap
	}
	return distance
}
