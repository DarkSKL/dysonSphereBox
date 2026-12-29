package build

// 文件职责：表示生产接口朝向西侧厂界的真实接线方向。
// 使用：机排择位、全厂旋转和独立槽位匹配共享同一组带头和内侧相邻点。
// 边界：只估算接驳代价，不更改连接或放行碰撞。物理邻点由装配端依据有向链确认。

import "math"

// westBoundaryHead 职责：保存实际带头和内侧相邻点。使用：机排朝向与厂界计价。边界：只有唯一内邻才有确定的出线方向。
// 入口的内侧点是下游，出口的内侧点是上游。
type westBoundaryHead struct {
	head, inner *placed
}

// outward 职责：返回由内向外的单位朝向。使用：各排统一切向。边界：纯升降及未知邻点不猜测水平来向。
func (port westBoundaryHead) outward() vector {
	if port.head == nil || port.inner == nil {
		return vector{}
	}
	return (denseStreetPort{head: port.head, inner: port.inner}).outward()
}

// approachCost 职责：估计旋转后至西侧厂界的代价。使用：左限与旋转后坐标同系。边界：只决定排序，不增加硬间距。
// 侧向接头预留一格引出，背向接头还需向东引出、折回和横移换道。
func (port westBoundaryHead) approachCost(turns int, left float64) float64 {
	if port.head == nil {
		return 0
	}
	p := denseRotateVector(port.head.a, turns)
	d := denseRotateVector(port.outward(), turns)
	return p.x - left + math.Abs(d.y) + 4*max(0, d.x)
}
