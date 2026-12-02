// 文件职责：调用真实量化及蓝图工作流并核对发布产物。使用：每个回归子进程执行一次；边界：所有验证为离线数值及编码证据。
package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/blueprint/build/workflow"
	"DysonSphereBox/helper/quant"
)

// caseResult 职责：保留每次尝试的输入、失败或核验数据。使用：JSONL 对比；边界：未得到的数据保持缺省，不伪造成功。
type caseResult struct {
	// Case、Label 与运行参数用于配对重放。
	Case                 caseInput `json:"input"`
	Label                string    `json:"label"`
	TimeoutMS            float64   `json:"timeoutMs"`
	CandidateConcurrency int       `json:"candidateConcurrency"`
	// Status、ErrorCode 和 Error 记录实际失败类别和完整错误串。
	Status    string `json:"status"`
	ErrorCode string `json:"errorCode,omitempty"`
	Error     string `json:"error,omitempty"`
	// 各计时字段分别记录量化、生成、内部 validation 阶段和发布后的严格核验。
	TotalMS            float64  `json:"totalMs"`
	SolveMS            float64  `json:"solveMs,omitempty"`
	GenerateMS         float64  `json:"generateMs,omitempty"`
	VerifyMS           float64  `json:"verifyMs,omitempty"`
	EngineValidationMS *float64 `json:"engineValidationMs,omitempty"`
	// InputCapacityMS 覆盖从生产端口核验开始到首个运输档位准备完成的墙钟时间。
	InputCapacityMS *float64                 `json:"inputCapacityMs,omitempty"`
	Stages          []build.PerformanceStage `json:"stages,omitempty"`
	// 量化的配方/设备/原料保留至生成失败，便于定位同型输入。
	PlanID          string             `json:"planId,omitempty"`
	DataVersion     string             `json:"dataVersion,omitempty"`
	Productions     []quant.Production `json:"productions,omitempty"`
	RawInputs       []quant.ItemRate   `json:"rawInputs,omitempty"`
	PlannedMachines int                `json:"plannedMachines,omitempty"`
	// 单位为格网面积，实体分类取自严格解码的最终记录。
	EnvelopeAreaGrid2          float64       `json:"envelopeAreaGrid2,omitempty"`
	OccupiedAreaGrid2          float64       `json:"occupiedAreaGrid2,omitempty"`
	BuildingFootprintAreaGrid2 float64       `json:"buildingFootprintAreaGrid2,omitempty"`
	EnvelopeAspectRatio        float64       `json:"envelopeAspectRatio,omitempty"`
	TowerCount                 int           `json:"towerCount,omitempty"`
	EntityCount                int           `json:"entityCount,omitempty"`
	EntityCountsByItem         map[int16]int `json:"entityCountsByItem,omitempty"`
	VerifiedMachines           int           `json:"verifiedMachines,omitempty"`
	BlueprintBytes             int           `json:"blueprintBytes,omitempty"`
	AreaCount                  int           `json:"areaCount,omitempty"`
	WinnerCandidateID          string        `json:"winnerCandidateId,omitempty"`
	CoordinateSpace            string        `json:"coordinateSpace,omitempty"`
	DensityApplied             *bool         `json:"densityApplied,omitempty"`
	AuditPassed                []string      `json:"auditPassed,omitempty"`
}

// evaluate 职责：编排并计量单例。使用：子进程；边界：超时、真实求解失败、真实生成失败及发布核验失败各自保留。
func evaluate(input caseInput, label string, timeout time.Duration, concurrency int) (row caseResult) {
	started := time.Now()
	row = caseResult{Case: input, Label: label, TimeoutMS: milliseconds(timeout), CandidateConcurrency: concurrency}
	defer func() { row.TotalMS = milliseconds(time.Since(started)) }()
	plan, err := quant.Solve(context.Background(), input.Quant)
	row.SolveMS = milliseconds(time.Since(started))
	if err != nil {
		row.recordError("solve_failed", err)
		return row
	}
	row.PlanID, row.DataVersion = plan.PlanID, plan.DataVersion
	row.Productions, row.RawInputs, row.PlannedMachines = plan.Productions, plan.RawInputs, plan.MachineCount
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var capacityStart time.Time
	ctx = build.WithWorkflowTracking(ctx, func(event workflow.ExecutionEvent) error {
		if event.Tool == "input.validate-production@1" && event.Status == "started" && capacityStart.IsZero() {
			capacityStart = event.Timestamp
		}
		if event.Tool == "input.compose-transport@1" && event.Status == "completed" && !capacityStart.IsZero() && row.InputCapacityMS == nil {
			duration := milliseconds(event.Timestamp.Sub(capacityStart))
			row.InputCapacityMS = &duration
		}
		return nil
	})
	ctx = build.WithPerformance(ctx, func(performance build.GenerationPerformance) {
		row.Stages = performance.Stages
		for _, stage := range row.Stages {
			if stage.Stage == "validation" {
				row.EngineValidationMS = &stage.DurationMs
			}
		}
	})
	generationStart := time.Now()
	result, err := build.Generate(ctx, build.Request{Plan: plan, Mode: input.Mode,
		Density: input.Density, Setting: input.Setting, SurfaceLayout: &input.Surface,
		CandidateConcurrency: concurrency, Name: input.name()})
	row.GenerateMS = milliseconds(time.Since(generationStart))
	if err != nil {
		row.recordError("generate_failed", err)
		if errors.Is(ctx.Err(), context.DeadlineExceeded) || row.ErrorCode == "GEN_E_TIMEOUT" {
			row.Status = "timeout"
		}
		return row
	}
	verificationStart := time.Now()
	err = verifyPublishedBlueprint(plan, result, &row)
	row.VerifyMS = milliseconds(time.Since(verificationStart))
	if err != nil {
		row.recordError("verification_failed", err)
		return row
	}
	if row.InputCapacityMS == nil || *row.InputCapacityMS < 0 || *row.InputCapacityMS > 10000 {
		row.recordError("verification_failed", fmt.Errorf("物料与设备端口的 10 秒核验门槛未通过"))
		return row
	}
	row.Status = "passed"
	return row
}

// recordError 职责：保留完整错误并提取领域码。使用：失败分支；边界：聚合错误文本不折叠为首个原因。
func (r *caseResult) recordError(status string, err error) {
	r.Status, r.Error = status, err.Error()
	var blueprintError *blueprint.Error
	var quantError *quant.Error
	switch {
	case errors.As(err, &blueprintError):
		r.ErrorCode = blueprintError.Code
	case errors.As(err, &quantError):
		r.ErrorCode = quantError.Code
	}
}

// verifyPublishedBlueprint 职责：严格解码、检查最终面积和物流塔、复核产能。使用：成功生成后；边界：从解码记录统计实体，不模拟游戏运行。
func verifyPublishedBlueprint(plan quant.Result, result build.Result, row *caseResult) error {
	row.WinnerCandidateID, row.BlueprintBytes = result.WinnerCandidateID, len(result.Blueprint)
	document, err := blueprint.Decode(result.Blueprint, true)
	if err != nil {
		return err
	}
	row.EntityCount, row.AreaCount = len(document.Buildings), len(document.Areas)
	row.EntityCountsByItem = document.Summary.ItemCounts
	stationID := int16(2103)
	if row.Case.Mode == 4 {
		stationID = 2104
	}
	row.TowerCount = row.EntityCountsByItem[2103] + row.EntityCountsByItem[2104]
	if row.TowerCount == 0 || row.EntityCountsByItem[stationID] != row.TowerCount {
		return fmt.Errorf("塔原型 %d 及数量不符合模式 %d", stationID, row.Case.Mode)
	}
	if !document.ChecksumValid || row.EntityCount != result.BuildingCount || row.AreaCount == 0 || row.AreaCount != result.Areas || result.SourcePlanID != plan.PlanID {
		return fmt.Errorf("编码校验、实体、区域计数或方案来源不一致")
	}
	if result.Statistics == nil || result.Statistics.Space == nil || result.LogisticsSummary == nil {
		return fmt.Errorf("缺少发布布局度量")
	}
	space := result.Statistics.Space
	row.EnvelopeAreaGrid2, row.OccupiedAreaGrid2 = space.EnvelopeAreaGrid2, space.OccupiedAreaGrid2
	row.BuildingFootprintAreaGrid2 = space.BuildingFootprintAreaGrid2
	metrics := result.LogisticsSummary.Metrics
	row.EnvelopeAspectRatio = metrics.EnvelopeAspectRatio
	if space.AreaCount != row.AreaCount || !positive(row.EnvelopeAreaGrid2) || !positive(row.OccupiedAreaGrid2) ||
		!positive(row.BuildingFootprintAreaGrid2) || !positive(row.EnvelopeAspectRatio) || metrics.RouteCrossings != 0 {
		return fmt.Errorf("布局包络、占地、区域或路线交叉数据异常")
	}
	if result.RuleAudit == nil || result.RuleAudit.QuantDataVersion != plan.DataVersion || result.RuleAudit.CoordinateSpace != "planet-surface" ||
		result.DensityReport == nil || result.DensityReport.Requested != row.Case.Density {
		return fmt.Errorf("缺少匹配本次数据和密度的球面数值核验")
	}
	row.DensityApplied = &result.DensityReport.Applied
	row.CoordinateSpace = result.RuleAudit.CoordinateSpace
	passed := map[string]bool{}
	for _, check := range result.RuleAudit.Checks {
		if check.Status == "passed" {
			row.AuditPassed = append(row.AuditPassed, check.RuleID)
			passed[check.RuleID] = true
		}
	}
	for _, required := range []string{"final-references", "pasted-connection-slots", "static-build-colliders", "station-spacing-ports"} {
		if !passed[required] {
			return fmt.Errorf("缺少已通过的硬规则 %s", required)
		}
	}
	return verifyMachines(plan, result, document.Buildings, row)
}

// verifyMachines 职责：从解码实体和绑定逐行核对设备、配方和满负荷能力。使用：容量验收；边界：期望需求沿用可信量化，额定能力按原版原型重算。
func verifyMachines(plan quant.Result, result build.Result, buildings []blueprint.Building, row *caseResult) error {
	dataset, err := quant.LoadVanillaDataset(plan.Dataset)
	if err != nil {
		return err
	}
	if len(result.Bindings) != len(plan.Productions) || result.Statistics.ProductionMachineCount != plan.MachineCount {
		return fmt.Errorf("量化、生成绑定或统计的制造设备数量不匹配")
	}
	seenProductions := make(map[int]bool, len(result.Bindings))
	seenMachines := make(map[int]bool, plan.MachineCount)
	for _, binding := range result.Bindings {
		index := binding.ProductionIndex
		if index < 0 || index >= len(plan.Productions) || seenProductions[index] {
			return fmt.Errorf("产线绑定 %d 无效或重复", index)
		}
		seenProductions[index] = true
		production := plan.Productions[index]
		capacity, err := quant.ValidatedProductionCapacity(dataset, production)
		if err != nil {
			return err
		}
		if len(binding.MachineIndices) != production.MachineCount || production.Capacity == nil ||
			capacity.OutputPerMachinePerMinute*float64(len(binding.MachineIndices))+1e-7 < production.OutputCount {
			return fmt.Errorf("产线 %d 配方 %d 的实体台数或能力不足", index, production.RecipeID)
		}
		for _, entity := range binding.MachineIndices {
			if entity < 0 || entity >= len(buildings) || seenMachines[entity] ||
				int(buildings[entity].ItemID) != production.MachineID || int(buildings[entity].RecipeID) != production.RecipeID {
				return fmt.Errorf("产线 %d 的实体 %d 无效、重复或原型/配方不匹配", index, entity)
			}
			seenMachines[entity] = true
		}
	}
	for index, entity := range buildings {
		if kind, _ := quant.MachineKind(int(entity.ItemID)); kind > 0 && !seenMachines[index] {
			return fmt.Errorf("制造实体 %d 无产线绑定", index)
		}
	}
	row.VerifiedMachines = len(seenMachines)
	return nil
}

// positive 职责：核对报告的真实正数。使用：空间指标；边界：拒绝无穷大及 NaN。
func positive(value float64) bool { return value > 0 && !math.IsInf(value, 0) }
