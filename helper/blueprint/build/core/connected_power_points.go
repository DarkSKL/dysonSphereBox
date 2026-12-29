package build

// 文件职责：为同一固定几何的全局供电域去重候选塔位。
// 使用：一次枚举中复用已验收编号或静态拒绝；边界：不复用覆盖不足结论，不跨编码、求解器、增量提交共享。

import "math"

// powerPointIndex 职责：为常见地面半格点建立有限的稠密表；使用：全局选塔的静态采样；边界：微调点、特殊高度和跨度过大的场景保留完整坐标。
type powerPointIndex struct {
	// lowX、lowY 职责：保存二倍格坐标的下界；使用：负数原点平移；边界：不改变世界位置。
	lowX, lowY int
	// width、height 职责：记录可直接寻址的矩形；使用：核验两轴；边界：零值只用原坐标。
	width, height int
	// slots 职责：保存编号加一或负一；使用：零表示未检查；边界：负号仅表示与消费者身份无关的静态拒绝。
	slots []int
	// other 职责：回退双精度坐标；使用：不在上述矩形半格内的点；边界：不将相邻分数坐标舍入。
	other map[vector]int
}

// newPowerPointIndex 职责：估算有界的半格覆盖范围；使用：不修改消费者和偏移；边界：限制密度和总槽数，不为孤立远点扩大内存。
func newPowerPointIndex(consumers []connectedPowerConsumer, offsets []vector) powerPointIndex {
	if len(consumers) < 2 || len(offsets) == 0 {
		return powerPointIndex{}
	}
	const bound = 262144
	lowX, lowY, highX, highY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for i := range consumers {
		p := consumers[i].center
		x, y := math.Round(p.x*2), math.Round(p.y*2)
		lowX, lowY = min(lowX, x), min(lowY, y)
		highX, highY = max(highX, x), max(highY, y)
	}
	dx, dy := 0., 0.
	for _, v := range offsets {
		dx = max(dx, math.Ceil(math.Abs(v.x*2)))
		dy = max(dy, math.Ceil(math.Abs(v.y*2)))
	}
	w, h := highX-lowX+2*dx+1, highY-lowY+2*dy+1
	capCells := max(2048, min(1024, len(consumers))*256)
	if !(w >= 1 && h >= 1 && w*h <= float64(capCells) && lowX-dx >= -bound && highX+dx <= bound && lowY-dy >= -bound && highY+dy <= bound) {
		return powerPointIndex{}
	}
	return powerPointIndex{lowX: int(lowX - dx), lowY: int(lowY - dy), width: int(w), height: int(h), slots: make([]int, int(w*h))}
}

// slot 职责：判定一个点能否无损定位；使用：地面半格查找；边界：不能精确往返和越界时回退。
func (p *powerPointIndex) slot(v vector) int {
	x, y := int(v.x*2), int(v.y*2)
	if v.z != 0 || float64(x) != v.x*2 || float64(y) != v.y*2 || uint(x-p.lowX) >= uint(p.width) || uint(y-p.lowY) >= uint(p.height) {
		return -1
	}
	return (y-p.lowY)*p.width + x - p.lowX
}

// lookup 职责：查找已完成静态判断的点；使用：合法编号从零开始；边界：负号与未知分开返回。
func (p *powerPointIndex) lookup(v vector) (int, bool) {
	if i := p.slot(v); i >= 0 {
		state := p.slots[i]
		if state < 0 {
			return -1, true
		}
		return state - 1, state > 0
	}
	num, exists := p.other[v]
	return num, exists
}

// store 职责：记忆静态合法编号或拒绝；使用：在单个求解器内部更新；边界：未覆盖某个消费者不构成静态拒绝。
func (p *powerPointIndex) store(v vector, n int) {
	if i := p.slot(v); i >= 0 {
		if n < 0 {
			p.slots[i] = -1
		} else {
			p.slots[i] = n + 1
		}
		return
	}
	if p.other == nil {
		p.other = make(map[vector]int)
	}
	p.other[v] = n
}
