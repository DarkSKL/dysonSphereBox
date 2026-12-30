package build

// 文件职责：识别在限坡窗口内能减少共用出货口的双消费联产。
// 使用：只对已有精确可行方案的小厂再筛选。边界：不扩大联产条件，不改变优先级、档位和设备总数。

import (
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// allowGradeCoproduct 职责：核对另一产物是否能独立外送或与消费端配对。
// 使用：分组前按规范边检查，余料须排在消费边之前，才能按同一行序出货。
// 边界：跨组共用仅接受直连同一工序取两物料，或有独立塔口且两组都留有机器余量的密铺工厂。
func allowGradeCoproduct(req Request, p productionLine, item int, parts []transportRowAllocation, graph *quant.FlowGraph) bool {
	if item == 0 || len(p.Outputs) != 2 || !req.Setting.DisableVerticalBelts || graph == nil {
		return false
	}
	other := p.Outputs[0].ItemID
	if item == other {
		other = p.Outputs[1].ItemID
	}
	var groups [2]int
	n, surplus, companion := 0, -1, -1
	shared := false
	for _, part := range parts {
		edge := graph.Edges[part.edge]
		switch edge.ItemID {
		case item:
			if n > 0 && groups[n-1] == part.edge {
				continue
			}
			if n == len(groups) || edge.FlowKind != "internal" {
				return false
			}
			groups[n] = part.edge
			n++
		case other:
			switch edge.FlowKind {
			case "leftover":
				if companion >= 0 || surplus >= 0 && surplus != part.edge {
					return false
				}
				surplus = part.edge
			case "internal":
				if surplus < 0 {
					return false
				}
				shared = shared || companion >= 0 && companion != part.edge
				companion = part.edge
			default:
				return false
			}
		default:
			return false
		}
	}
	if n != 2 || surplus < 0 {
		return false
	}
	if companion < 0 {
		// 余料已独立，密铺保留紧凑的原行。普通架构允许按两个消费端分别出货。
		return req.Density != densityDense && exact.Equal(edgeAmount(graph.Edges[surplus]), p.netOutputs[other])
	}
	first, second := graph.Edges[groups[0]], graph.Edges[groups[1]]
	if exact.Equal(exact.Mul(edgeAmount(graph.Edges[surplus]), p.netOutputs[item]), exact.Mul(edgeAmount(first), p.netOutputs[other])) {
		return true
	}
	if !shared {
		to := graph.Edges[companion].TargetNodeID
		if to == first.TargetNodeID || to == second.TargetNodeID {
			return req.Mode == 1
		}
	}
	if req.Density != densityDense || req.Mode != 3 && req.Mode != 4 {
		return false
	}
	unit := exact.MustQuo(p.facts.ConfiguredGrossOutputs[item], exact.Int(int64(p.MachineCount)))
	return !exact.MustQuo(edgeAmount(first), unit).IsInt() && !exact.MustQuo(edgeAmount(second), unit).IsInt()
}

// gradeTerminalPolicy 按可复用的实体出货口决定是否允许按余料分组。
type gradeTerminalPolicy uint8

const (
	internalDemandOnly   gradeTerminalPolicy = iota // 只按内部工序分配。
	wholeTerminalDemand                             // 内耗占整台机器，另一产物分给多个工序。
	allowPartialTerminal                            // 直连另可独立一台不满载尾机，另一产物整批给单个工序。
)

// dedicatedGradeTerminal 职责：核实主产物的内耗能否独占已配置的机器。
// 使用：限坡小厂优先将全部余料分给前一组设备，内部用户独占后一组。边界：另一产物必须全部内用，不能有第二余料或喷涂需求。
func dedicatedGradeTerminal(graph *quant.FlowGraph, rows []*transportRow, parts []transportRowAllocation, order []int, item int, unit materialRate, policy gradeTerminalPolicy) bool {
	if policy == internalDemandOnly || len(order) != 2 || graph.Edges[order[0]].FlowKind != "leftover" || graph.Edges[order[1]].FlowKind != "internal" {
		return false
	}
	first := -1
	shared := false
	for _, p := range parts {
		e := graph.Edges[p.edge]
		if e.ItemID == item {
			continue
		}
		if e.FlowKind != "internal" || p.to < 0 || p.to >= len(rows) || p.role != recipeInputRole {
			return false
		}
		if first < 0 {
			first = rows[p.to].owner
		}
		shared = shared || first != rows[p.to].owner
	}
	demand := edgeAmount(graph.Edges[order[1]])
	if shared {
		return exact.MustQuo(demand, unit).IsInt()
	}
	// 余料超过单机产能，且内耗不到一台时，只拆出一台独供。两端向上取整之和仍须与设备数精确相等。
	return policy == allowPartialTerminal && first >= 0 && exact.Cmp(demand, unit) < 0 && exact.Cmp(edgeAmount(graph.Edges[order[0]]), unit) > 0
}
