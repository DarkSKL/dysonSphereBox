package build

// 文件职责：在直连的入口草案被实际消费端完全替代时，证明集中入口不再产生新物理方案。
// 使用：只在就近入口整轮失败后检查。边界：不改变其它拓扑、机排、原料数、端口数量和装配验证。

// ConsumerBoundInputs 职责：证明每条无生产源的运输路线都以生产行的实际取料点为终点。
// 使用：分行器以生产节点身份分配来源和去向。装配会拒绝没有端点的取料行。联合西界只读入口数和共同西界，
// 或将草案横坐标重置为西界、纵坐标重置为真实端点，两份草案的高度均为零、方向均朝东。
// 边界：没有工序、穿厂直通边、循环、分级及未知物料边均保留独立重试。
func (input *PreparedInput) ConsumerBoundInputs(specs []ConnectedCandidateSpec) bool {
	if input == nil || input.request.Mode != 1 || input.policy == nil || input.policy.mode != 1 || input.graph == nil ||
		len(input.request.productions) == 0 || input.request.Setting.UseMixed || hasCascadeOutputs(input.graph) {
		return false
	}
	// 监测专口、整排独立外供还会改变行间的物料分配。即便端点都齐全，也保留切片供料的集中回退。
	if len(input.request.productions) > 1 && input.request.Setting.EnableFlowMonitor && !input.request.Setting.EnableIntermediateBuffer {
		return false
	}
	for _, s := range specs {
		if s.LegacyInputs || input.preferWholeInputRows(s) {
			return false
		}
	}
	for _, component := range input.graph.Components {
		if component.Cyclic {
			return false
		}
	}
	producers := make(map[string]bool, len(input.request.productions))
	for _, node := range input.graph.Nodes {
		if node.Kind != "production" {
			continue
		}
		if node.ID == "" || node.ProductionIndex < 0 || node.ProductionIndex >= len(input.request.productions) {
			return false
		}
		producers[node.ID] = true
	}
	if len(producers) != len(input.request.productions) {
		return false
	}
	found := false
	for _, edge := range input.graph.Edges {
		from, to := producers[edge.SourceNodeID], producers[edge.TargetNodeID]
		switch edge.FlowKind {
		case "external-input":
			if !to || from {
				return false
			}
			found = true
		case "internal":
			if !from || !to {
				return false
			}
		case "target-output", "leftover":
			if !from || to {
				return false
			}
		default:
			return false
		}
	}
	return found
}
