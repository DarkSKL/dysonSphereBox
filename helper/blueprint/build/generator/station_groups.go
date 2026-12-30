package generator

// 文件职责：在塔供给方案之间确定候选组的先后次序。
// 使用：受限坡度时优先保留平直进出站所需的展开空间。边界：保持候选数、既有窗口、验收与同组次序。

import (
	"context"
	"reflect"

	core "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/blueprint/build/workflow"
)

// stationTrialSet 将同一窗口内的专用产线与通用塔场分轮，专用产线需要通过完整物理与形状检查。
type stationTrialSet struct {
	Kind   string `json:"kind"`
	Window string `json:"window"`
}

// stationTrialSets 职责：向工作流提供本次规格表中实际存在的轮次。
// 使用：只在有内嵌物流塔时读取本次输入的坡度限制。边界：复杂联产的专用优先组保持原位。
func stationTrialSets(key workflow.ArtifactKey[[]core.StationCandidateSpec], inputKey workflow.ArtifactKey[*core.PreparedInput]) workflow.StateProvider {
	return workflow.StateProvider{Name: "station.trial-sets", Type: reflect.TypeFor[[]stationTrialSet](), Requires: []workflow.Artifact{key.Ref(), inputKey.Ref()}, Resolve: func(_ context.Context, s *workflow.StepContext) (any, error) {
		specs, err := workflow.Read(s, key)
		if err != nil {
			return nil, err
		}
		limited := false
		for _, spec := range specs {
			if spec.MallCells.TowerInfill {
				input, err := workflow.Read(s, inputKey)
				if err != nil {
					return nil, err
				}
				limited = input.RequiresBeltRamps()
				break
			}
		}
		return stationTrialOrder(specs, limited), nil
	}}
}

// stationTrialOrder 职责：把坡道展开空间不足的单塔凹位试排放到外置塔之后。
// 使用：只有存在通用方案时才调整组序。无外置解时仍可完整尝试凹位，成图继续验收。
// 边界：含专用汇入塔的组不移动。保持各轮的排序和窗口规则。
func stationTrialOrder(specs []core.StationCandidateSpec, limited bool) []stationTrialSet {
	found := map[string]bool{}
	var preserveMall bool
	for _, spec := range specs {
		kind := spec.ProductionTrialClass()
		found[kind] = true
		if kind == "mall" && !spec.MallCells.TowerInfill {
			preserveMall = true
		}
	}
	sets := make([]stationTrialSet, 0, len(found))
	var deferred []stationTrialSet
	for _, kind := range []string{"recovery-skyline", "fixed", "periodic", "foundry-overflow", "mall", "mall-alternate", "collider", "refinery-cells", "refinery", "regional-priority", "native-output-ratios", "terminal-supply-shares", "coproduct-overflow", "terminal-seams", "production-street", "whole-row-supply", "priority", "general"} {
		if found[kind] {
			window := "settled"
			if kind == "mall" || kind == "priority" || kind == "native-output-ratios" {
				window = "finite"
			}
			set := stationTrialSet{Kind: kind, Window: window}
			if limited && found["general"] && ((kind == "mall" && !preserveMall) || kind == "mall-alternate") {
				deferred = append(deferred, set)
				continue
			}
			sets = append(sets, set)
		}
	}
	return append(sets, deferred...)
}

// SelectStationSet 在本轮独占工作区内取对应的实际塔规格，保持窗口中的稳定顺序。
func (t *toolset) SelectStationSet(_ context.Context, s *workflow.StepContext, args stationTrialSet) error {
	specs, err := workflow.Read(s, t.keys.station)
	if err != nil {
		return err
	}
	selected := make([]core.StationCandidateSpec, 0, len(specs))
	for _, spec := range specs {
		if spec.ProductionTrialClass() == args.Kind {
			selected = append(selected, spec)
		}
	}
	return workflow.Stage(s, t.keys.station, selected)
}
