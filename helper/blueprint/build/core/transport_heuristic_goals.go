package build

// 文件职责：剔除多终点下界计算中被同一平面格其它后缀完全支配的项。
// 使用：每次运输搜索固定目标之后；边界：只缩减启发式计算，不删除真实可达目标、改变其端口权限或后缀代价。

import "math"

// transportGoalBound 职责：聚合一次寻路中不变的目标数据。使用：逐节点下界估算。
// 边界：只用于排序和停机判定，原始候选及接驳权限仍由真实终点表持有。
type transportGoalBound struct {
	point        vector
	cost         float64
	length       int
	potential    float64
	hasPotential bool
}

// transportGoalBounds 原地压紧本次搜索私有的后缀副本，避免每个邻格多次索引同一目标。
func transportGoalBounds(goals []transportGoalBound, field *transportCorridorPotential) []transportGoalBound {
	indices := transportHeuristicGoals(goals)
	for i, index := range indices {
		// 下标严格递增，改写目标不会覆盖后面仍需读取的项。
		goals[i] = goals[index]
		if field != nil {
			goals[i].potential, goals[i].hasPotential = field.distanceAt(goals[i].point)
		}
	}
	return goals[:len(indices)]
}

// transportGoalEstimate 对每个目标只算一次网格距离，保持节点数、升降和势场三种下界的原运算次序。
func transportGoalEstimate(point vector, goals []transportGoalBound, field *transportCorridorPotential, penalizeHeight bool) (float64, int) {
	cost, length := math.Inf(1), math.MaxInt
	potential, hasPotential := 0., false
	if field != nil {
		potential, hasPotential = field.distanceAt(point)
	}
	for i := range goals {
		g := &goals[i]
		horizontal := math.Abs(point.x-g.point.x) + math.Abs(point.y-g.point.y)
		vertical := math.Abs(point.z - g.point.z)
		length = min(length, int(math.Ceil(horizontal+vertical))+g.length)
		elevation := elevationCostBound(point.z, g.point.z, horizontal, vertical, penalizeHeight)
		if hasPotential && g.hasPotential {
			horizontal = max(horizontal, math.Abs(potential-g.potential))
		}
		cost = min(cost, horizontal+elevation+g.cost)
	}
	return cost, length
}

// transportHeuristicGoals 职责：保留足以计算相同代价及长度下界的目标下标；使用：大量不同高度接驳点共享平面坐标时；边界：同一平面格的势能相同，垂直松弛距离为 1.5 倍高度差，严格比较不添加容差。
func transportHeuristicGoals(goals []transportGoalBound) []int {
	if len(goals) == 1 {
		return []int{0}
	}
	indices := make([]int, 0, len(goals))
	columns := make(map[[2]float64][]int)
	for i, goal := range goals {
		column := [2]float64{goal.point.x, goal.point.y}
		columns[column] = append(columns[column], i)
	}
	for i, candidate := range goals {
		dominated := false
		for _, j := range columns[[2]float64{candidate.point.x, candidate.point.y}] {
			if i == j {
				continue
			}
			other := goals[j]
			height := math.Abs(candidate.point.z - other.point.z)
			if other.cost+1.5*height <= candidate.cost && other.length <= candidate.length-int(math.Ceil(height)) {
				// 完全相等时保留原来的第一项，避免相互支配导致集合为空。
				if height != 0 || other.cost < candidate.cost || other.length < candidate.length || j < i {
					dominated = true
					break
				}
			}
		}
		if !dominated {
			indices = append(indices, i)
		}
	}
	return indices
}
