package build

// 文件职责：把普通带网终检的高密度空间桶改为按登记顺序追加的紧凑链。
// 使用：范围可估算时为单次检查借用纯数字暂存；边界：稀疏和出界格回落原哈希，不改变碰撞半径、窄相位或错误顺序。

import (
	"DysonSphereBox/helper/blueprint/build/placement"
	"sync"
)

// worldSpanChain 职责：保存一个格首末引用的序号加一；使用：始终从末尾追加；边界：零为空。
type worldSpanChain struct{ head, tail int }

// worldSpanMember 职责：关联一项登记和同一桶下一项；使用：逐格稳定访问；边界：对象编号可为零，下一项以零结束。
type worldSpanMember struct{ id, next int }

// worldSpanGrid 职责：稠密存储有界三维桶；使用：查询中按坐标展开；边界：不持有对象、回调或蓝图指针。
type worldSpanGrid struct {
	// low、size 职责：保存三轴起点和长度；使用：核对范围；边界：允许负坐标。
	low, size [3]int
	// chains 职责：保存每个格可达的首末成员；使用：每次借用前清空；边界：越界由外层哈希处理。
	chains []worldSpanChain
	// members 职责：按登记顺序保存编号；使用：一个对象可在多个格各登记一次；边界：不跨检查复用链关系。
	members []worldSpanMember
}

// key 职责：无损映射三维桶；使用：登记和读取；边界：不截断越界索引。
func (g *worldSpanGrid) key(p [3]int) (int, bool) {
	x, y, z := p[0]-g.low[0], p[1]-g.low[1], p[2]-g.low[2]
	if uint(x) >= uint(g.size[0]) || uint(y) >= uint(g.size[1]) || uint(z) >= uint(g.size[2]) {
		return 0, false
	}
	return (x*g.size[1]+y)*g.size[2] + z, true
}

// add 职责：按原插入次序链接格内编号；使用：上层已经验证桶号；边界：成员只追加，不移除。
func (g *worldSpanGrid) add(key, id int) {
	g.members = append(g.members, worldSpanMember{id: id})
	n := len(g.members)
	c := &g.chains[key]
	if c.tail == 0 {
		c.head = n
	} else {
		g.members[c.tail-1].next = n
	}
	c.tail = n
}

// ordinaryCrossingBuffers 职责：按检查独占暂存纯数字数组；使用：并发检查各自借用，归还前断开哈希；边界：不缓存判定或建筑对象，避免保留超大图。
var ordinaryCrossingBuffers sync.Pool

// ordinaryCrossingCover 职责：估算普通带的世界桶域；使用：包住端点、抬升量和带宽；边界：面积异常、稀疏、超大或太小均使用原索引。
func ordinaryCrossingCover(positions []vector, count int) (origin, size [3]int, volume int) {
	if count < 32 || count > 65536 || len(positions) == 0 {
		return
	}
	p := positions[0]
	low, high := placement.Vector{p.x, p.y, p.z}, placement.Vector{p.x, p.y, p.z}
	for _, v := range positions[1:] {
		low[0], low[1], low[2] = min(low[0], v.x), min(low[1], v.y), min(low[2], v.z)
		high[0], high[1], high[2] = max(high[0], v.x), max(high[1], v.y), max(high[2], v.z)
	}
	const margin = .2 + ordinaryBeltRadius + 1e-6
	pad := placement.Vector{margin, margin, margin}
	cover := worldSpatialBounds(low.Sub(pad), high.Add(pad), 3)
	v := 1
	for axis := range size {
		d := cover.high[axis] - cover.low[axis] + 1
		if d < 1 || d > min(65536, count*6)/v {
			return
		}
		size[axis] = d
		v *= d
	}
	return cover.low, size, v
}

// newOrdinaryCrossingIndex 职责：创建独占的普通带终检索引；使用：每次重新确定范围并清空标记；边界：调用者必须在检查返回后释放，任何候选均从空索引开始。
func newOrdinaryCrossingIndex(positions []vector, count int) *ordinaryBeltSpanIndex {
	low, size, n := ordinaryCrossingCover(positions, count)
	if n == 0 {
		return &ordinaryBeltSpanIndex{spans: make([]ordinaryBeltBounds, 0, count)}
	}
	s, _ := ordinaryCrossingBuffers.Get().(*ordinaryBeltSpanIndex)
	if s == nil {
		s = &ordinaryBeltSpanIndex{}
		s.occupied.compact = &worldSpanGrid{}
	}
	g := s.occupied.compact
	g.low, g.size = low, size
	if cap(g.chains) < n {
		g.chains = make([]worldSpanChain, n)
	} else {
		g.chains = g.chains[:n]
		clear(g.chains)
	}
	if cap(g.members) < count*3 {
		g.members = make([]worldSpanMember, 0, count*3)
	} else {
		g.members = g.members[:0]
	}
	if cap(s.spans) < count {
		s.spans = make([]ordinaryBeltBounds, 0, count)
	} else {
		s.spans = s.spans[:0]
	}
	marks := s.occupied.query.marks
	if cap(marks) < count {
		marks = make([]uint32, count)
	} else {
		marks = marks[:count]
		clear(marks)
	}
	s.occupied = worldSpatialIndex{compact: g, query: collisionQueryMarks{marks: marks}}
	return s
}

// releaseOrdinaryCrossingIndex 职责：只回收有界数字缓冲；使用：所有成功、冲突和取消出口；边界：不持有异常区域哈希，超出阈值直接释放。
func releaseOrdinaryCrossingIndex(s *ordinaryBeltSpanIndex) {
	g := s.occupied.compact
	if g == nil || cap(g.chains) > 16384 || cap(g.members) > 32768 || cap(s.spans) > 8192 {
		return
	}
	s.occupied.cells = nil
	ordinaryCrossingBuffers.Put(s)
}
