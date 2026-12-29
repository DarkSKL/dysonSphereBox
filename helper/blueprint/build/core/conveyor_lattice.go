package build

// 文件职责：把有向动作归并为可复用的整数网格状态，保留同坐标的非支配来向。
// 使用：主路按六邻格展开，端点允许分数前后缀；边界：只改变软成本和有依据的支配关系，不替代逐段净空和预留检查。

// conveyorMove 职责：缓存单个方向的动作增量与后继状态。使用：整数边按方向查表，不重复计算角度和升降。边界：非零步必有平面方向或升降符号，next 为零仅表示尚未计算。
type conveyorMove struct {
	next    uint16
	eighths uint8
}

// conveyorPosition 职责：保存已识别的真实来向和六个轴向动作。使用：相同来向在各坐标共享计算；边界：不包含占位或实体权限。
type conveyorPosition struct {
	bearing conveyorBearing
	moves   [len(transportNeighborOffsets) + len(gradeNeighborOffsets) - 4]conveyorMove
}

// conveyorLattice 职责：预制整数网格上可达的动作和安全支配差值。使用：包初始化后只读；边界：分数接驳的非整数余量另存于本次搜索。
type conveyorLattice struct {
	index     map[conveyorBearing]uint16
	positions []conveyorPosition
	excess    []uint8
}

// buildConveyorLattice 职责：由零来向按与实际求路相同的几何推进求闭包。使用：与连续动作共用定义；边界：整数步每次至少消耗一格余量或仅改变升降符号。
func buildConveyorLattice() conveyorLattice {
	grid := conveyorLattice{index: map[conveyorBearing]uint16{{}: 0}, positions: []conveyorPosition{{}}}
	for i := 0; i < len(grid.positions); i++ {
		for j, delta := range conveyorMotionOffsets {
			state := grid.positions[i].bearing
			cost := state.advance(vector{}, delta, nil)
			id, found := grid.index[state]
			if !found {
				id = uint16(len(grid.positions))
				grid.index[state] = id
				grid.positions = append(grid.positions, conveyorPosition{bearing: state})
			}
			grid.positions[i].moves[j] = conveyorMove{id, uint8(cost)}
		}
	}
	for _, a := range grid.positions {
		for _, b := range grid.positions {
			grid.excess = append(grid.excess, conveyorMaxExcess(a.bearing, b.bearing))
		}
	}
	return grid
}

// conveyorGrid 职责：保存独立于具体地图的整数动作表。使用：所有候选共享只读转移和支配界。边界：分数余量留在单次搜索中，不写回公共切片和索引。
var conveyorGrid = buildConveyorLattice()

// conveyorMaxExcess 职责：给出 a 相对 b 在任意相同后续折线上的最大额外代价上界，单位为八分格。
// 使用：同一格点只剪一定无法胜出的来向。边界：第一次平移后两者方向相同，仅紧弯余量和上一个直角的入向可能影响下一次转弯；第一次升降后两者升降历史完全相同。
func conveyorMaxExcess(a, b conveyorBearing) uint8 {
	// 第一段方向相同后，折点产生的新历史也相同，此时只需覆盖下一次转向的差额。
	future := func(x, y conveyorBearing) int {
		extra := 0
		if x.turnRemaining > y.turnRemaining {
			extra = 12
		}
		if x.previous != 0 && (x.previous != y.previous || x.turnRemaining > y.turnRemaining) {
			extra += conveyorReturnExtra
		}
		return extra
	}
	extra := 0
	if a.heading != b.heading {
		// 枚举八种后继，包括只会在分数后缀上出现的斜向。用趋近于零的共同步长保守判断下一弯。
		for _, delta := range [...]vector{{1, 0, 0}, {1, 1, 0}, {0, 1, 0}, {-1, 1, 0}, {-1, 0, 0}, {-1, -1, 0}, {0, -1, 0}, {1, -1, 0}} {
			left, right := a, b
			delta.x, delta.y = delta.x*2*conveyorMotionEpsilon, delta.y*2*conveyorMotionEpsilon
			diff := left.advance(vector{}, delta, nil) - right.advance(vector{}, delta, nil)
			extra = max(extra, diff+future(left, right))
		}
	} else {
		extra = future(a, b)
	}
	if b.climbing && (!a.climbing || a.lift != b.lift) {
		extra += 4
	}
	if a.lift != 0 && (a.lift != b.lift || a.liftRemaining > b.liftRemaining) {
		extra += 8
		if a.lift < 0 {
			extra += conveyorDipExtra
		}
	}
	return uint8(extra)
}

// conveyorStates 职责：只为分数入口延迟分配额外来向。使用：一条连续前缀对应一个搜索实例；边界：水平步消耗前缀余量后只可能为整数，所有额外来向都源于同一个入口。
type conveyorStates struct{ extra []conveyorPosition }

// register 职责：用无损的方向、连续直段和高度余量确定来向编号；使用：入口和非整数过渡；边界：不对分数余量取整。
func (states *conveyorStates) register(b conveyorBearing) uint16 {
	if id, ok := conveyorGrid.index[b]; ok {
		return id
	}
	for i := range states.extra {
		if states.extra[i].bearing == b {
			return uint16(len(conveyorGrid.positions) + i)
		}
	}
	id := uint16(len(conveyorGrid.positions) + len(states.extra))
	states.extra = append(states.extra, conveyorPosition{bearing: b})
	return id
}

// position 职责：按编号取当前搜索的来向。使用：展开时访问；边界：仅本地追加额外来向，整数表全程只读。
func (states *conveyorStates) position(id uint16) *conveyorPosition {
	if int(id) < len(conveyorGrid.positions) {
		return &conveyorGrid.positions[id]
	}
	return &states.extra[int(id)-len(conveyorGrid.positions)]
}

// move 职责：读取整格动作，首次遇到分数余量时求精确后继。使用：每个邻格仅查一次；边界：额外切片增长后重新定位写槽。
func (states *conveyorStates) move(id uint16, direction int) conveyorMove {
	position := states.position(id)
	next := position.moves[direction]
	if next.next != 0 {
		return next
	}
	state := position.bearing
	next.eighths = uint8(state.advance(vector{}, conveyorMotionOffsets[direction], nil))
	next.next = states.register(state)
	states.extra[int(id)-len(conveyorGrid.positions)].moves[direction] = next
	return next
}

// excess 职责：读取未来动作差额上界；使用：旧来向已更便宜时尝试安全剪枝；边界：分数余量按最宽上界处理，避免在热循环重复枚举扇区。
func (states *conveyorStates) excess(a, b uint16) float64 {
	if int(a) < len(conveyorGrid.positions) && int(b) < len(conveyorGrid.positions) {
		return float64(conveyorGrid.excess[int(a)*len(conveyorGrid.positions)+int(b)]) / 8
	}
	// 水平转弯最多 40，当前及下一弯各预留 12 和窄回头代价，起坡和反坡最多 12 加短促回升代价。
	return float64(40+2*12+2*conveyorReturnExtra+4+8+conveyorDipExtra) / 8
}

// alternative 职责：定位同坐标的可松弛来向。使用：相同历史比较真实已行代价，跨来向只有全部后续都不能改善时才跳过；边界：同价仍比较节点数，权重搜索允许重开。
func (states *conveyorStates) alternative(arena *transportNodeArena, head *transportPathNode, id uint16, cost float64, length int, exact bool) (*transportPathNode, bool) {
	var same *transportPathNode
	for old := head; old != nil; {
		if old.bearing == id {
			if old.closed && exact || old.distance < cost || old.distance == cost && old.length <= length {
				return nil, false
			}
			same = old
		} else if old.distance <= cost {
			limit := old.distance + states.excess(old.bearing, id)
			if limit < cost || limit == cost && old.length <= length {
				return nil, false
			}
		}
		if old.peer == 0 {
			break
		}
		slot := old.peer - 1
		old = &arena.blocks[slot>>8][slot&255]
	}
	return same, true
}

// conveyorMotionFloor 职责：给出到目标包络仍必需的最低转弯和起坡代价。使用：与原距离下界相加；边界：忽略障碍、紧弯和目标后缀，折返允许拆成两次直角，保持下界一致。
func conveyorMotionFloor(s conveyorBearing, point, low, high vector) float64 {
	horizontal, vertical := uint8(0), uint8(0)
	if point.x < low.x {
		horizontal = 1
	} else if point.x > high.x {
		horizontal = 5
	}
	if point.y < low.y {
		vertical = 3
	} else if point.y > high.y {
		vertical = 7
	}
	turn := func(to uint8) int {
		if s.heading == 0 {
			return 0
		}
		angle := (s.heading - to) & 7
		return [...]int{0, 3, 6, 9, 12}[min(angle, 8-angle)]
	}
	total := 0
	switch {
	case horizontal != 0 && vertical != 0:
		total = min(turn(horizontal), turn(vertical)) + 6
	case horizontal != 0:
		total = turn(horizontal)
	case vertical != 0:
		total = turn(vertical)
	}
	if point.z < low.z && (!s.climbing || s.lift != 1) || point.z > high.z && (!s.climbing || s.lift != -1) {
		total += 4
	}
	return float64(total) / 8
}

// gradeFrontier 职责：有界引导搜索按来向保留最便宜的连续进线。使用：坡道同时有十二个方向。
// 边界：仍按真实运动代价更新，已展开的父链不改写，后续各步仍核对全部净空限制。
func (states *conveyorStates) gradeFrontier(arena *transportNodeArena, head *transportPathNode, id uint16, cost float64, length int) (*transportPathNode, bool) {
	h := states.position(id).bearing.heading
	for old := head; old != nil; {
		if old.bearing == id || states.position(old.bearing).bearing.heading == h {
			if old.distance < cost || old.distance == cost && old.length <= length {
				return nil, false
			}
			return old, true
		}
		if old.peer == 0 {
			break
		}
		slot := old.peer - 1
		old = &arena.blocks[slot>>8][slot&255]
	}
	return nil, true
}
