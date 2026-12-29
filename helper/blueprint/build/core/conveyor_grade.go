package build

// 文件职责：在没有解除坡度限制的科技时，给装配、寻路和落地校验提供同一项约束。
// 使用：候选在网格中走缓坡，最终按实际贴图锚点核算每条有向带。
// 边界：只处理传送带到传送带的实物连接，分拣器、塔接口和设备层叠各有其自身规则。

import "math"

// conveyorGradeOK 职责：用格与层的比例排除原地升降和过短的坡道。
// 使用：预排时为球面经向收缩与曲率保留余地，主路每走一格最多升降半层。
// 边界：非整数接头每升一层至少展开一格半，最终以实际世界坐标为准。
func conveyorGradeOK(a, b vector) bool {
	dx, dy, dz := b.x-a.x, b.y-a.y, b.z-a.z
	return 2.25*dz*dz <= dx*dx+dy*dy
}

// gradeOK 职责：读取本候选的坡度策略。使用：非主路的引线、合流和端点连接。
// 边界：不限制未勾选此项的布局。
func (env *transportEnvironment) gradeOK(a, b vector) bool {
	return !env.disableVerticalBelts || conveyorGradeOK(a, b)
}

// conveyorRouteSteps 职责：给正向和反向寻路提供一致的可逆步进。
// 使用：受限时只沿主轴平走或同时变高半层，允许沿相邻轴拐弯继续爬升。
// 边界：上坡和下坡都不能只改变高度，原有六邻域次序不变。
func (env *transportEnvironment) conveyorRouteSteps() []vector {
	if env.disableVerticalBelts {
		return gradeNeighborOffsets[:]
	}
	return transportNeighborOffsets[:]
}

// gradeNeighborOffsets 职责：定义半层网格的有向步长。使用：上下坡均有四个来向。
// 边界：前四项与常规平移一致，后八项是独立动作，不复用垂直边的代价。
var gradeNeighborOffsets = [...]vector{
	{-1, 0, 0}, {0, 1, 0}, {1, 0, 0}, {0, -1, 0},
	{-1, 0, .5}, {0, 1, .5}, {1, 0, .5}, {0, -1, .5},
	{-1, 0, -.5}, {0, 1, -.5}, {1, 0, -.5}, {0, -1, -.5},
}

// conveyorMotionOffsets 职责：按原六向、缓坡八向排列预计算的方向变化。
// 使用：状态表只建一次。边界：路由器只能从当前科技允许的邻域取出动作。
var conveyorMotionOffsets = append(transportNeighborOffsets[:], gradeNeighborOffsets[4:]...)

// surfaceGradeOK 职责：核验有向带在原型世界中的实际坡度。使用：最终核验及宣称可贴的每个纬格。
// 边界：以起点法向为上，仅在平面采用 Y 轴，法向上的位移不能超过弦长的 60%。
func surfaceGradeOK(a, b vector, planar bool) bool {
	dx, dy, dz := b.x-a.x, b.y-a.y, b.z-a.z
	dist2 := dx*dx + dy*dy + dz*dz
	if !(dist2 > 0) {
		return false
	}
	if planar {
		return dy*dy <= .36*dist2
	}
	// 球面投影最终会写入单精度坐标。旋转到另一条经线时，末位舍入可能跨越 0.60。
	// 所有宣称可落地的纬格都保留同一余量，不能靠换经度消除超限。
	const sphericalLimit = .60 - .0004
	r2 := a.x*a.x + a.y*a.y + a.z*a.z
	dot := a.x*dx + a.y*dy + a.z*dz
	return r2 > 0 && dot*dot <= sphericalLimit*sphericalLimit*r2*dist2
}

// resetRouteSearch 职责：按当前科技选择定位精度，保留同一通道内高低不同的状态。
// 使用：每次有向或独立寻路初始化。边界：未开启坡度限制时继续复用原有整数页表。
func (env *transportEnvironment) resetRouteSearch(start vector) {
	env.searchIndex.resetGrid(start, env.minimum, env.maximum, env.disableVerticalBelts)
}

// routeGridPoint 职责：确认反向格网及定长键能无损表示此点。使用：正反搜索前置检查。
// 边界：分数接头只有半层且横纵整格时才能参与，其他分数仍走完整坐标。
func (env *transportEnvironment) routeGridPoint(p vector) bool {
	if env.disableVerticalBelts {
		p.z *= 2
	}
	return transportGoalExactGrid(p)
}

// probeKey 职责：在固定队列的探测半径内唯一编码三轴距离。使用：局部闭域检查。
// 边界：受限路线一步变高不超过半层，转换后偏移仍不超过队列长度。
func (env *transportEnvironment) probeKey(origin, p vector) uint32 {
	if env.disableVerticalBelts {
		origin.z *= 2
		p.z *= 2
	}
	return transportGoalProbeKey(origin, p)
}

// routeLengthFloor 职责：计算还需要的最少节数。使用：限长寻路与并列候选比较。
// 边界：缓坡在水平推进过程中改变高度，两个分量不可相加。
func (env *transportEnvironment) routeLengthFloor(horizontal, vertical float64) float64 {
	if env.disableVerticalBelts {
		return math.Max(horizontal, 2*vertical)
	}
	return horizontal + vertical
}

// blockedLevel 职责：补充整格建筑障碍查不到的半层节点。使用：目标接入与双向扩展。
// 边界：只对受限模式追加查询，预留所有权和明确复用目标仍由调用者判断。
func (env *transportEnvironment) blockedLevel(p vector) bool {
	return env.disableVerticalBelts && p.z != float64(int(p.z)) && env.blocked[p]
}

// RequiresBeltRamps 职责：告知候选调度是否必须为升降保留水平空间。
// 使用：仅查询冻结请求中的开关，避免复制整份量化计划。边界：无请求时不启用。
func (input *PreparedInput) RequiresBeltRamps() bool {
	return input != nil && input.request.Setting.DisableVerticalBelts
}
