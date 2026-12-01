package build

// 文件职责：将真实路径证据映射到规范边、塔口坐标与独立货包负载。

import (
	"context"
	"fmt"
	"math"
	"slices"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
)

// PacketBeltLoad 职责：记录实体带满负荷下的件数和货包占用；使用：有集装设备的物流报表；边界：全局带档位额定仍是单件。
type PacketBeltLoad struct {
	BuildingIndex    int     `json:"buildingIndex"`
	ItemID           int     `json:"itemId"`
	ItemsPerMinute   float64 `json:"itemsPerMinute"`
	PacketsPerMinute float64 `json:"packetsPerMinute"`
	ItemsPerPacket   int     `json:"itemsPerPacket"`
}

// StationPortAddress 职责：关联真实塔和有方向的带槽；使用：同塔多个同料端点的报表；边界：Slot 是零基原版槽。
type StationPortAddress struct {
	StationIndex int  `json:"stationIndex"`
	Slot         int8 `json:"slot"`
}

func (b *builder) reportPackedColliderTransport(ctx context.Context, rs []blueprint.Building, frame *surfaceEncoding) error {
	if err := validateStationPorts(ctx, rs, 0); err != nil {
		return err
	}
	units, loads, err := provePackedColliderNetwork(ctx, rs, frame)
	if err != nil {
		return err
	}
	report := b.logistics
	report.Lanes = nil
	report.ExternalPorts = nil
	report.PacketBelts = nil
	nodes := map[string]quant.FlowNode{}
	for _, node := range b.flowGraph.Nodes {
		nodes[node.ID] = node
	}
	for _, edge := range b.flowGraph.Edges {
		var actual float64
		for _, u := range units {
			add := func(path []int, belt int, rate float64) {
				actual += rate
				report.Lanes = append(report.Lanes, TransportLane{EdgeID: edge.ID, ItemID: edge.ItemID, SourceNodeID: edge.SourceNodeID, TargetNodeID: edge.TargetNodeID,
					FlowKind: edge.FlowKind, RatePerMinute: rate, CapacityPerMinute: packedPortCapacity, Utilization: rate / packedPortCapacity,
					BuildingIndices: path, InternalConnected: edge.FlowKind == "internal"})
				if belt < 0 {
					return
				}
				slot := rs[belt].InputFromSlot
				if edge.FlowKind == "target-output" {
					slot = rs[belt].OutputToSlot
				}
				report.ExternalPorts = append(report.ExternalPorts, BoundaryPort{EdgeID: edge.ID, ItemID: edge.ItemID, Kind: edge.FlowKind,
					RatePerMinute: rate, BuildingIndex: belt, StationPort: &StationPortAddress{StationIndex: u.tower, Slot: slot}})
			}
			switch {
			case edge.FlowKind == "external-input" && edge.ItemID == packedHeavy:
				for i, belt := range u.ports[packedHeavy] {
					path := append([]int{u.tower}, u.feedRoutes[i]...)
					path = append(append(path, u.merge), u.paths[packedHeavy]...)
					add(path, belt, loads[belt].items)
				}
			case edge.FlowKind == "external-input" && (edge.ItemID == packedOre || edge.ItemID == packedContainer):
				belt := u.ports[edge.ItemID][0]
				add(append([]int{u.tower}, u.paths[edge.ItemID]...), belt, loads[belt].items)
			case edge.FlowKind == "external-input" && edge.ItemID == packedDose:
				belt := u.ports[packedDose][0]
				furnaceDose := loads[u.ports[packedOre][0]].items / 60
				switch nodes[edge.TargetNodeID].ItemID {
				case packedIron:
					add(append([]int{u.tower}, u.doseFurnace...), belt, furnaceDose)
				case packedProduct:
					add(append([]int{u.tower}, u.doseCollider...), belt, loads[belt].items-furnaceDose)
				default:
					return packedColliderError("供剂端未匹配实际制造工序")
				}
			case edge.FlowKind == "internal" && edge.ItemID == packedIron && nodes[edge.SourceNodeID].ItemID == packedIron && nodes[edge.TargetNodeID].ItemID == packedProduct:
				add(slices.Clone(u.internal), -1, float64(u.colliderCount*30))
			case edge.FlowKind == "target-output" && edge.ItemID == packedProduct:
				belt := u.ports[packedProduct][0]
				add(append(slices.Clone(u.paths[edge.ItemID]), u.tower), belt, loads[belt].items)
			default:
				return packedColliderError("实际布局没有该规范物料边")
			}
		}
		if math.Abs(actual-edge.RatePerMinute) > math.Max(1e-6, edge.RatePerMinute*1e-8) {
			return transportAllocationError(edge, actual, "实体集装布局的最终实体流量与规范边不符")
		}
	}
	for i, r := range rs {
		if !surfaceIsBelt(r.ItemID) {
			continue
		}
		load := loads[i]
		report.PacketBelts = append(report.PacketBelts, PacketBeltLoad{i, load.item, load.items, load.items / float64(load.packetSize), load.packetSize})
	}
	appendUniqueRuleChecks(b,
		LogisticsCheck{RuleID: "native-piler-material-access", Status: "passed", Message: fmt.Sprintf("%d组独立单件塔供给，经原版实体集装与实物合流、全窗喷涂、逐机取放和终端回塔核验", len(units))},
		LogisticsCheck{RuleID: "native-piler-game-runtime", Status: "unverified", Message: "持续供电、物流塔外供和整厂存档运行依赖游戏工况；货包能力仅用于已核对的实体带"},
	)
	boundaries := map[int]bool{}
	for _, p := range report.ExternalPorts {
		if p.Kind == "external-input" {
			boundaries[p.BuildingIndex] = true
		}
	}
	report.Metrics.ExternalInputCount = len(boundaries)
	return checkReportedLogisticsConservation(b)
}

// checkReportedPackedBeltCapacity 独立核对运输拓扑报告的每一实体，普通带和机出按单件计。
func checkReportedPackedBeltCapacity(b *builder, rs []blueprint.Building) error {
	packetReport := b.logistics.PacketBelts
	i := 0
	for id, r := range rs {
		if !surfaceIsBelt(r.ItemID) {
			continue
		}
		if i >= len(packetReport) {
			return packedColliderError("逐实体带容量记录缺失")
		}
		load := packetReport[i]
		i++
		if load.BuildingIndex != id || (load.ItemsPerPacket != 1 && load.ItemsPerPacket != 2 && load.ItemsPerPacket != 4) ||
			load.ItemsPerPacket > 1 && load.ItemID != packedHeavy || load.ItemID <= 0 ||
			load.ItemsPerMinute < 0 || load.PacketsPerMinute < 0 ||
			math.Abs(load.PacketsPerMinute*float64(load.ItemsPerPacket)-load.ItemsPerMinute) > 1e-6 ||
			load.PacketsPerMinute > b.logistics.BeltCapacityPerMinute+1e-6 {
			return packedColliderError("实体带货包与件数上限不符")
		}
	}
	if i != len(packetReport) {
		return packedColliderError("货包报告包含非实物带")
	}
	appendUniqueRuleChecks(b, LogisticsCheck{RuleID: "shared-belt-capacity", Status: "passed", Message: "按最终带实体累计消费、供剂及回塔货流。集装设施下游按已证实体使用双件或四件货包，其他带保持单件"})
	return nil
}
