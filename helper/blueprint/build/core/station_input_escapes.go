package build

// 文件职责：为物流塔、消费行和生产行的真实端口联合预留有限通道。
// 使用：全场布线前按组调用；边界：只组合原规则允许的接驳点，不预留整列，不改变实际寻路预算。

import "sort"

// stationEscapeChoice 职责：保存已核验的有限出口及精确占位；边界：只供预留组合，不创建实体。
type stationEscapeChoice struct {
	points []vector
	shapes []packingShape
}

// stationEscapePort 职责：绑定真实端点及其合法出口；使用：同组联合选择；边界：不交换物料身份。
type stationEscapePort struct {
	source  *placed
	choices []stationEscapeChoice
}

// stationEscapesConflict 职责：复用连续预留的原半径和精确段距；边界：包围盒只做宽相位，不允许不同物料共享虚拟端点。
func stationEscapesConflict(a, b stationEscapeChoice) bool {
	for _, x := range a.shapes {
		for _, y := range b.shapes {
			if x.high[0] < y.low[0] || y.high[0] < x.low[0] || x.high[1] < y.low[1] || y.high[1] < x.low[1] || x.high[2] < y.low[2] || y.high[2] < x.low[2] {
				continue
			}
			if surfaceSpanDistanceSquared(x.span, y.span) < .46*.46-1e-6 {
				return true
			}
		}
	}
	return false
}

// chooseStationEscapes 职责：按同塔或同行的端口及候选原序联合选择；边界：只限制预留组合尝试，耗尽时不登记部分保护，不改变实际路线搜索能力。
func chooseStationEscapes(ports []stationEscapePort) []int {
	selected := make([]int, len(ports))
	for i := range selected {
		selected[i] = -1
	}
	attempts := 0
	var search func(int) bool
	search = func(n int) bool {
		if n == len(ports) {
			return true
		}
		for i, c := range ports[n].choices {
			attempts++
			if attempts > 100000 {
				return false
			}
			valid := true
			for j := 0; j < n; j++ {
				if stationEscapesConflict(c, ports[j].choices[selected[j]]) {
					valid = false
					break
				}
			}
			if !valid {
				continue
			}
			// 前瞻只排除与当前选择全部冲突的剩余口，不剪掉任何可兼容候选。
			for j := n + 1; j < len(ports) && valid; j++ {
				any := false
				for _, other := range ports[j].choices {
					if stationEscapesConflict(c, other) {
						continue
					}
					ok := true
					for k := 0; k < n; k++ {
						if stationEscapesConflict(other, ports[k].choices[selected[k]]) {
							ok = false
							break
						}
					}
					if ok {
						any = true
						break
					}
				}
				if !any {
					valid = false
				}
			}
			if valid {
				selected[n] = i
				if search(n + 1) {
					return true
				}
				selected[n] = -1
			}
		}
		return false
	}
	if search(0) {
		return selected
	}
	return nil
}

// reserveStationInputEscapes 职责：按塔保护真实外供及入塔口，再依次处理消费行和生产行。
// 使用：全场寻路前；边界：只统计塔口预留数，无塔口时不做生产出口预留。
func (env *transportEnvironment) reserveStationInputEscapes(routes []*transportRoute) int {
	if env.densePorts == nil || !env.densePorts.strictBelts {
		return 0
	}
	groups := map[*placed][]*transportRoute{}
	towers := []*placed{}
	seen := map[*placed]bool{}
	for _, r := range routes {
		if r == nil || (r.from == nil) == (r.to == nil) || r.boundary == nil || !surfaceIsStation(r.boundary.record.ItemID) || r.start == nil || r.end == nil {
			continue
		}
		endpoint := r.transportSource()
		if r.to == nil {
			endpoint = r.end
		}
		if seen[endpoint] {
			continue
		}
		seen[endpoint] = true
		if _, ok := groups[r.boundary]; !ok {
			towers = append(towers, r.boundary)
		}
		groups[r.boundary] = append(groups[r.boundary], r)
	}
	count := 0
	for _, tower := range towers {
		count += env.reserveStationEscapeGroup(groups[tower], stationBoundaryEnd)
	}
	env.reserveStationConsumerEntries(routes)
	if len(towers) > 0 {
		env.reserveStationProductionEscapes(routes)
	}
	return count
}

// reserveStationConsumerEntries 职责：按实际消费行联合选择短入口；使用：塔外供路线；边界：只规划合法portal，不能完整组合时不登记部分结果。
func (env *transportEnvironment) reserveStationConsumerEntries(routes []*transportRoute) int {
	if env.densePorts == nil || !env.densePorts.strictBelts {
		return 0
	}
	groups := map[*transportRow][]*transportRoute{}
	rows := []*transportRow{}
	seen := map[*placed]bool{}
	for _, r := range routes {
		if r == nil || r.from != nil || r.to == nil || r.boundary == nil || !surfaceIsStation(r.boundary.record.ItemID) || r.start == nil || r.end == nil || seen[r.end] {
			continue
		}
		seen[r.end] = true
		if _, ok := groups[r.to]; !ok {
			rows = append(rows, r.to)
		}
		groups[r.to] = append(groups[r.to], r)
	}
	count := 0
	for _, row := range rows {
		count += env.reserveStationEscapeGroup(groups[row], stationConsumerEnd)
	}
	return count
}

// reserveStationProductionEscapes 职责：按真实生产行联合选择合法短出口；使用：存在塔边界的生产路线；边界：不改变物料路径或实体，所有实际路线仍执行原搜索与完整规则。
func (env *transportEnvironment) reserveStationProductionEscapes(routes []*transportRoute) int {
	if env.densePorts == nil || !env.densePorts.strictBelts {
		return 0
	}
	groups := map[*transportRow][]*transportRoute{}
	rows := []*transportRow{}
	seen := map[*placed]bool{}
	for _, r := range routes {
		if r == nil || r.from == nil || r.to == nil || r.from.line == nil || r.start == nil || r.end == nil || seen[r.transportSource()] {
			continue
		}
		seen[r.transportSource()] = true
		if _, ok := groups[r.from]; !ok {
			rows = append(rows, r.from)
		}
		groups[r.from] = append(groups[r.from], r)
	}
	count := 0
	for _, row := range rows {
		count += env.reserveStationEscapeGroup(groups[row], stationProductionEnd)
	}
	return count
}

// stationEscapeEnd 职责：区分已分组路线的预留端；使用：联合选点时确定端口和朝向；边界：不改变原料、生产和交付路线的端点身份。
type stationEscapeEnd uint8

// 端口来源只决定接驳朝向。分组与去重仍由各入口按首次出现顺序完成。
const (
	// stationBoundaryEnd 职责：标识塔端；使用：外供沿塔口方向，交付沿原入塔方向；边界：不旋转机器行。
	stationBoundaryEnd stationEscapeEnd = iota
	// stationConsumerEnd 职责：标识消费端；使用：按消费行旋转后的入口方向预留末端；边界：不改变实际供给起点。
	stationConsumerEnd
	// stationProductionEnd 职责：标识生产端；使用：按生产行旋转后的出口方向预留起点；边界：不改变实际消费末端。
	stationProductionEnd
)

// reserveStationEscapeGroup 职责：按相同的高度、方向和净空规则选择一组接驳点。
// 使用：塔口、消费端和生产端分别传入已去重的单组路线；边界：低层整组无解再尝试全高，不提交部分预留。
// 逻辑流：按原序枚举端口和邻格 => 联合检查连续带段冲突 => 仅在整组可行时按端口顺序登记。
func (env *transportEnvironment) reserveStationEscapeGroup(routes []*transportRoute, end stationEscapeEnd) int {
	count := 0
	for _, maximumHeight := range []float64{4, transportMaxHeight} {
		ports := []stationEscapePort{}
		for _, r := range routes {
			source, target := r.transportSource(), r.end
			var endpoint *placed
			var preferred vector
			var sourceSide bool
			switch end {
			case stationBoundaryEnd:
				endpoint, preferred, sourceSide = source, denseExternalStep(r), true
				if r.to == nil {
					endpoint, preferred, sourceSide = target, vector{x: -1}, false
				}
			case stationConsumerEnd:
				endpoint, preferred, sourceSide = target, denseRotateVector(vector{x: -1}, r.to.quarterTurns), false
			case stationProductionEnd:
				endpoint, preferred, sourceSide = source, denseRotateVector(vector{x: -1}, r.from.quarterTurns), true
			}
			port := stationEscapePort{source: endpoint}
			outward := env.densePorts.outward(endpoint, preferred, sourceSide)
			directions := append([]vector(nil), transportNeighborOffsets[:]...)
			sort.SliceStable(directions, func(i, j int) bool {
				a, b := directions[i], directions[j]
				return a.x*outward.x+a.y*outward.y > b.x*outward.x+b.y*outward.y
			})
			for _, portal := range env.densePortals(endpoint, source, target, preferred, sourceSide, false, maximumHeight) {
				exit := portal.points[len(portal.points)-1]
				prefix := make([]packingShape, 0, len(portal.points)-1)
				previous := env.densePorts.world(portal.points[0])
				for _, p := range portal.points[1:] {
					nextWorld := env.densePorts.world(p)
					prefix = append(prefix, beltPackingShape(previous, nextWorld))
					previous = nextWorld
				}
				for _, delta := range directions {
					next := vector{exit.x + delta.x, exit.y + delta.y, exit.z + delta.z}
					if next.x < env.minimum.x || next.x > env.maximum.x || next.y < env.minimum.y || next.y > env.maximum.y || next.z < 0 || next.z > transportMaxHeight || env.blocked[beltCell(next)] || !env.densePorts.nodeClear(next, nil) || env.reservedByOther(next, source, target) || !env.denseTransportStepClear(exit, next) || !env.reservedSpanClear(exit, next, source, target) {
						continue
					}
					choice := stationEscapeChoice{points: append(append([]vector(nil), portal.points...), next)}
					choice.shapes = append(append([]packingShape(nil), prefix...), beltPackingShape(previous, env.densePorts.world(next)))
					port.choices = append(port.choices, choice)
				}
			}
			ports = append(ports, port)
		}
		selected := chooseStationEscapes(ports)
		if selected == nil {
			continue
		}
		for i, which := range selected {
			port := ports[i]
			points := port.choices[which].points
			for j := 1; j < len(points); j++ {
				env.reserveTransportSpan(points[j-1], points[j], port.source)
				// 原生塔口有分数坐标，不能四舍五入为独占整数格：
				// 其粗格可能覆盖世界坐标中不相交的相邻口。整段预留仍由同一精确段距保护。
			}
			count++
		}
		break
	}
	return count
}
