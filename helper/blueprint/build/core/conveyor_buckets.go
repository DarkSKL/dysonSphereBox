package build

// 文件职责：为连续带段提供按高度分层的稠密占位表，在工厂外沿及远端稀疏区域继续使用完整格坐标。
// 使用：每个候选独占一份。边界：不跨候选复用代价，不改变闭格覆盖、访问次序、冲突或坡道规则。

import "math"

// conveyorPlanes 职责：把工厂主体内经常访问的整数格直接映射到桶号。
// 使用：只为实际触及的层分配编号，零代表空格。边界：超出范围的格始终走三维稀疏表。
type conveyorPlanes struct {
	// x,y 是最小格坐标，width,height 记录含外缘的行列尺寸。
	x, y, width, height int
	// layers 从 -1 层开始，包含地面水平带在格界下方触及的闭格。
	layers [transportMaxHeight + 2][]uint32
	// cells 只存实际有带的桶，不在格面上预建空交叉点。
	cells []conveyorJunction
}

// conveyorLineLink 职责：保存某一格内连续段的登记顺序。使用：索引区间从一开始，零为结束。
// 边界：只登记已存在的单位带段及接驳，最大蓝图的三十万条带和逐段闭格引用均可由 uint32 表示。
type conveyorLineLink struct {
	id, next uint32
}

// prepareBuckets 职责：按已放置的带节数为主体索引估算容量。使用：装配完静态轮廓、登记第一节传送带前。
// 边界：大而稀疏的选区或无有限包络时不申请整层内存。容量只影响初始分配，不限制后续布线。
func (c *conveyorOccupancy) prepareBuckets(n int) {
	if n < 64 || c.geometry == nil || !c.geometry.footprintReady || len(c.lines) > 0 {
		return
	}
	lo, hi := c.geometry.footprintLow, c.geometry.footprintHigh
	x, y := math.Floor(lo.x)-2, math.Floor(lo.y)-2
	w, h := math.Ceil(hi.x)-x+3, math.Ceil(hi.y)-y+3
	// 单层最多 128K 个桶号，且候选主体每节带分摊不超过 16 个格位。
	if !(w >= 1 && h >= 1 && w*h <= float64(min(n*16, 128<<10))) {
		return
	}
	capHint := min(n, 32768)
	c.planes = &conveyorPlanes{x: int(x), y: int(y), width: int(w), height: int(h), cells: make([]conveyorJunction, 0, capHint*4)}
	c.lines = make([]surfaceBeltSpan, 0, capHint)
	c.links = make([]conveyorLineLink, 0, capHint*12)
	c.edges = make(map[[2]*placed]bool, capHint)
	c.bins = make(map[[3]int]*conveyorJunction)
}

// junction 职责：无分配读取已登记的桶。使用：路由评分、周期接缝和撤回接驳共用。边界：返回的指针只在下一次登记前有效。
func (c *conveyorOccupancy) junction(x, y, z int) *conveyorJunction {
	if p := c.planes; p != nil && uint(x-p.x) < uint(p.width) && uint(y-p.y) < uint(p.height) && uint(z+1) < uint(len(p.layers)) {
		level := p.layers[z+1]
		if level == nil {
			return nil
		}
		id := level[(y-p.y)*p.width+(x-p.x)]
		if id == 0 {
			return nil
		}
		return &p.cells[id-1]
	}
	return c.bins[[3]int{x, y, z}]
}

// openJunction 职责：按需创建一层编号及实际触及的桶。使用：闭格覆盖全部格点。边界：坐标不截位，跨界段可同时写入两种索引。
func (c *conveyorOccupancy) openJunction(x, y, z int) *conveyorJunction {
	if p := c.planes; p != nil && uint(x-p.x) < uint(p.width) && uint(y-p.y) < uint(p.height) && uint(z+1) < uint(len(p.layers)) {
		level := p.layers[z+1]
		if level == nil {
			level = make([]uint32, p.width*p.height)
			p.layers[z+1] = level
		}
		at := (y-p.y)*p.width + (x - p.x)
		id := level[at]
		if id == 0 {
			p.cells = append(p.cells, conveyorJunction{})
			id = uint32(len(p.cells))
			level[at] = id
		}
		return &p.cells[id-1]
	}
	key := [3]int{x, y, z}
	bin := c.bins[key]
	if bin == nil {
		bin = &conveyorJunction{}
		c.bins[key] = bin
	}
	return bin
}

// appendLine 职责：将带段加入本桶尾部，失效该格原有的全部方向代价。使用：真实占位及临时接入。边界：不重排先前的段。
func (c *conveyorOccupancy) appendLine(bin *conveyorJunction, id int) {
	c.links = append(c.links, conveyorLineLink{id: uint32(id)})
	slot := uint32(len(c.links))
	if bin.last == 0 {
		bin.first = slot
	} else {
		c.links[bin.last-1].next = slot
	}
	bin.last = slot
	clear(bin.cost[:])
}

// unlinkLine 职责：从指定桶撤回一项软占位。使用：实际接驳前调用。边界：只更改当前桶，段号在本轮寻路中保持稳定。
func (c *conveyorOccupancy) unlinkLine(bin *conveyorJunction, id int) {
	var prev uint32
	for slot := bin.first; slot != 0; slot = c.links[slot-1].next {
		edge := c.links[slot-1]
		if int(edge.id) == id {
			if prev == 0 {
				bin.first = edge.next
			} else {
				c.links[prev-1].next = edge.next
			}
			if bin.last == slot {
				bin.last = prev
			}
			clear(bin.cost[:])
			return
		}
		prev = slot
	}
}
