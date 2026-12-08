package industryplan

import (
	"errors"
	"slices"

	"DysonSphereBox/helper/quant"
)

// ProgressTrace 表达规划器实际观察到的决策，不包含建筑、存档或内部错误详情。
type ProgressTrace struct {
	Kind            string
	Reason          string
	ExpansionFactor float64
	Quant           *quant.Result
	ItemID          int
	DroneBudget     int
	DroneCapacity   int
	ToPlanetID      int64
	MachineCount    int
}

// retainedFactoryMoveTrace 按实际迁移的块读取主产物和设备台数，不以原失败块代替。
func retainedFactoryMoveTrace(previous Result, from, to int64, block string) *ProgressTrace {
	for _, site := range previous.Planets {
		if site.PlanetID != from {
			continue
		}
		if index := slices.Index(site.BlockIDs, block); index >= 0 && index < len(site.Plan.Productions) {
			row := site.Plan.Productions[index]
			return &ProgressTrace{Kind: "factory-move-trial", ToPlanetID: to, ItemID: row.MainItemID, MachineCount: row.MachineCount}
		}
	}
	return nil
}

// traceExpansionProcess 发布工艺切换或整档核验，不替换当前施工计数。
func traceExpansionProcess(progress func(Progress), kind, process string) {
	if progress != nil {
		progress(Progress{Trace: &ProgressTrace{Kind: kind, Reason: process}})
	}
}

// traceExpansionGrade 发出整档核验或结束回执。只有被保留的完整方案提供非零的核验倍率。
func traceExpansionGrade(progress func(Progress), verifiedFactor float64) {
	if progress == nil {
		return
	}
	kind := "expansion-trial-ended"
	if verifiedFactor > 0 {
		kind = "expansion-verified"
	}
	progress(Progress{Trace: &ProgressTrace{Kind: kind, ExpansionFactor: verifiedFactor}})
}

// expansionProcessProgress 复用上档同一工艺时不重复发布，普通工地回执保持原样。
func expansionProcessProgress(progress func(Progress)) func(Progress) {
	if progress == nil {
		return nil
	}
	var trial, verified string
	return func(p Progress) {
		if p.Trace != nil {
			switch p.Trace.Kind {
			case "process-trial":
				if trial == p.Trace.Reason {
					return
				}
				trial = p.Trace.Reason
				if verified != trial {
					verified = ""
				}
			case "process-verified":
				if verified == p.Trace.Reason {
					return
				}
				verified = p.Trace.Reason
			case "process-fallback":
				trial = ""
			}
		}
		progress(p)
	}
}

// publishConsolidationTrace 发布同一交付目标下已核验工地数，试排不替换已验物料图。
func publishConsolidationTrace(progress func(Progress), kind string, planetID int64, retained, baseline int, acceptedPlan *quant.Result) {
	if progress != nil {
		progress(Progress{
			Phase: "consolidate", PlanetID: planetID, Completed: retained, Total: baseline,
			Trace: &ProgressTrace{Kind: kind, Quant: acceptedPlan},
		})
	}
}

// publishLayoutTrace 标记工位派发或已核验回执，不把中间落位次数当作一次星球通过。
func publishLayoutTrace(progress func(Progress), p Progress, kind string, reused bool) {
	p.Trace = &ProgressTrace{Kind: kind}
	if reused && kind == "site-checked" {
		p.Trace.Reason = "reused"
	}
	progress(p)
}

// repairTrace 从已知错误类型提取调整依据。其它错误不猜测原因。
func repairTrace(err error) *ProgressTrace {
	var power *PowerLoadError
	var source *SourcePlacementError
	var factory *FactoryPlacementError
	var fleet *LocalFleetError
	reason := ""
	switch {
	case errors.As(err, &power):
		reason = "power"
	case errors.As(err, &source):
		reason = "source"
	case errors.As(err, &factory):
		reason = "factory"
	case errors.As(err, &fleet):
		return &ProgressTrace{Kind: "repair", Reason: "local-fleet", ItemID: fleet.ItemID, DroneBudget: fleet.Required, DroneCapacity: fleet.Capacity}
	}
	return &ProgressTrace{Kind: "repair", Reason: reason}
}
