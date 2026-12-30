package build

// 文件职责：用成品实际型号与原计划外口核对整图带爪负荷。使用：成品说明步骤，含未换档及锁档的蓝图。
// 边界：不读取候选的残量或缓存，不增删实体。可行分流不保证游戏内实际分配、塔外配送与持续产量。

import (
	"context"
	"fmt"
	"time"

	"DysonSphereBox/helper/blueprint/build/internal/throughput"
)

// addTransportCapacity 职责：为四种常规模式给出统一的成图余量说明。使用：重读同一编码版本的记录，不允许任何假设换档。
// 边界：先尝试所有带爪均不超过额定的 95%，再试额定值。未证实、混带、预算不足均不得当作有余量或硬性无解。
func (v *ResultTransportUpgrade) addTransportCapacity(ctx context.Context, input *PreparedInput, r Result) {
	req := input.request
	if req.Mode < 1 || req.Mode > 4 || r.LogisticsSummary == nil || r.BuildingCount <= 0 || len(r.statisticsRecords) != r.BuildingCount {
		return
	}
	sealed := LogisticsCheck{RuleID: "plan-transport-headroom", Status: "unverified", Message: "未能确认整网运力。请复核各口供料、出货和分拣器档位，按游戏内持续产量验收。"}
	budget := 100 * time.Millisecond
	if end, ok := ctx.Deadline(); ok {
		budget = min(budget, time.Until(end)-500*time.Millisecond)
	}
	sprayed, recycle := false, false
	for _, line := range req.Plan.Productions {
		sprayed = sprayed || line.IncreasePoints != 0 || line.ProliferatorMode != 0
		recycle = recycle || line.RecipeID == 58 || line.RecipeID == 121
	}
	switch {
	case req.Setting.UseMixed:
		sealed.Message = "混带方案未核验整网余量。请检查共用带的取料顺序和持续供料。"
	case sprayed:
		sealed.Message = "喷涂方案未核验整网余量。请同时检查增产剂供给和主料流量。"
	case budget <= 0:
		sealed.Message = "本次未留出整网核对时间。请按原计划流量接线，在游戏内核对持续产量。"
	case ctx.Err() == nil:
		local, cancel := context.WithTimeout(ctx, budget)
		defer cancel()
		lines, ports, ok := transportEndpoints(r.Bindings, r.LogisticsSummary.ExternalPorts)
		if ok {
			assessment := throughput.ReportCapacity(local, r.statisticsRecords, req.Plan, lines, ports, 95, input.dataset)
			if assessment.Feasible {
				sealed.Status = "passed"
				sealed.Message = "按原计划各口流量，单层运输存在所有带爪负荷不超过额定 95% 的分流。实际取料顺序与塔外配送需在游戏内验证。"
			} else if local.Err() == nil {
				assessment = throughput.ReportCapacity(local, r.statisticsRecords, req.Plan, lines, ports, 100, input.dataset)
				if assessment.Feasible {
					sealed.Status = "warning"
					sealed.Message = "按原计划各口流量，单层运输在额定容量内可行，未确认能留出 5% 余量。可提高带爪档位后重试。"
				}
			}
			if assessment.Feasible && assessment.LocalStockSlots > 0 {
				sealed.Message += fmt.Sprintf(" 其中 %d 个同塔仓储槽仅按实体进出带的等量交接核算，未计入初始库存或跨塔供给。", assessment.LocalStockSlots)
			}
			if assessment.Feasible && assessment.SplitLines > 0 {
				sealed.Message += fmt.Sprintf(" 这组分流中有 %d 条产线的机组负荷不同。先检查产线 #%d 的建筑 #%d 和 #%d，预计分别使用约 %.1f%% 和 %.1f%% 的产能。", assessment.SplitLines, assessment.Production+1, assessment.Light, assessment.Heavy, assessment.Minimum*100, assessment.Maximum*100)
			}
		}
		if local.Err() != nil && sealed.Status == "unverified" {
			sealed.Message = "整网余量核对到达时限。请按原计划流量接线，在游戏内核对持续产量。"
		}
	}
	if recycle {
		sealed.Message += " 回流配方启动前需预先投料，稳态运力按毛流计算。"
	}
	v.checks = append(v.checks, sealed)
	v.bytes += int64(len(sealed.Message) + 256)
}
