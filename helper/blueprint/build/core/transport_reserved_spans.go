package build

// 文件职责：保护已规划接口通道的连续几何，而不只是离散端点。
// 使用：现有原料出口预留与所有路由搜索共用；边界：只拒绝外来路线穿过未完成接口，当前端点拥有者继续执行原物理检查。

import "DysonSphereBox/helper/blueprint/build/placement"

// transportReservedBounds 职责：保存预约段的世界包围盒；使用：整批预约和同桶段筛选；边界：区间相切继续核对精确段距。
type transportReservedBounds struct {
	low, high placement.Vector
}

// disjoint 职责：判断两个闭合包围盒是否确定分离；使用：预约段宽相位；边界：相切或无法比较时交回窄相位。
func (bounds transportReservedBounds) disjoint(other transportReservedBounds) bool {
	return bounds.high[0] < other.low[0] || other.high[0] < bounds.low[0] ||
		bounds.high[1] < other.low[1] || other.high[1] < bounds.low[1] ||
		bounds.high[2] < other.low[2] || other.high[2] < bounds.low[2]
}

// transportReservedSpan 职责：保存一个固定短通道及其真实所有者；使用：候选环境私有宽相位；边界：不创建实际传送带。
type transportReservedSpan struct {
	owner  *placed
	span   surfaceBeltSpan
	bounds transportReservedBounds
}

// reserveTransportSpan 职责：把预定短通道登记到共同空间桶；使用：原料头外两步出口；边界：登记后不随路线试探变化。
func (env *transportEnvironment) reserveTransportSpan(first, second vector, owner *placed) {
	if env.densePorts == nil {
		return
	}
	a, b := env.densePorts.world(first), env.densePorts.world(second)
	low, high := beltPackingBounds(a, b)
	bounds := transportReservedBounds{low, high}
	number := len(env.reservedSpans)
	if number == 0 {
		env.reservedSpanBounds = bounds
	} else {
		for axis := range low {
			env.reservedSpanBounds.low[axis] = min(env.reservedSpanBounds.low[axis], low[axis])
			env.reservedSpanBounds.high[axis] = max(env.reservedSpanBounds.high[axis], high[axis])
		}
	}
	env.reservedSpans = append(env.reservedSpans, transportReservedSpan{owner, surfaceBeltSpan{ends: [2]placement.Vector{a, b}}, bounds})
	env.reservedSpanIndex.add(worldSpatialBounds(low, high, 4), number)
}

// reservedSpanClear 职责：核对整段不会横穿其他接口的连续出口；使用：分数portal、整数A*、提交复核。
// 边界：仍使用原带段半径及端点身份；未启用预留或没有密铺索引时直接沿用原路径。
func (env *transportEnvironment) reservedSpanClear(first, second vector, source, target *placed) bool {
	if len(env.reservedSpans) == 0 || env.densePorts == nil {
		return true
	}
	if slot, shift := env.densePorts.integerEdges.slot(first, second); slot >= 0 && uint64(len(env.reservedSpans)) < uint64(manyReservedOwners) {
		return env.integerReservedSpanClear(first, second, uint32(slot), integerEdgeDirection(first, second, shift), source, target)
	}
	return env.reservedWorldSpanClear(env.densePorts.world(first), env.densePorts.world(second), source, target)
}

// reservedWorldSpanClear 职责：以当前环境的带中心核验连续预留。使用：接驳试探复用同一次投影，普通寻路由 reservedSpanClear 转入。
// 边界：仍按原 .23 米半径逐轴构造包围盒，只有严格分离才提前返回；相切时保留完整段距和所有权检查。
func (env *transportEnvironment) reservedWorldSpanClear(a, b placement.Vector, source, target *placed) bool {
	return env.visitReservedIntersections(a, b, func(number int) bool {
		owner := env.reservedSpans[number].owner
		return owner == source || owner == target
	})
}

// visitReservedIntersections 用投影后的实际带段查询预留索引，供整数边缓存和接驳复核共用。
// 边界：只报告精确相交的预留段，所有权由本次查询判断，回调返回 false 时提前停止。
func (env *transportEnvironment) visitReservedIntersections(a, b placement.Vector, visit func(int) bool) bool {
	var bounds transportReservedBounds
	for axis := range a {
		bounds.low[axis] = min(a[axis], b[axis]) - .23
		bounds.high[axis] = max(a[axis], b[axis]) + .23
		if bounds.low[axis] > env.reservedSpanBounds.high[axis] || bounds.high[axis] < env.reservedSpanBounds.low[axis] {
			return true
		}
	}
	span := surfaceBeltSpan{ends: [2]placement.Vector{a, b}}
	return !env.reservedSpanIndex.any(worldSpatialBounds(bounds.low, bounds.high, 4), func(number int) bool {
		reserved := &env.reservedSpans[number]
		if bounds.disjoint(reserved.bounds) {
			return false
		}
		return surfaceSpanDistanceSquared(span, reserved.span) < .46*.46-1e-6 && !visit(number)
	})
}
