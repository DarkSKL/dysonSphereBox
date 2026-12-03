package main

// 文件职责：调用真实量化及蓝图工作流并核对发布产物。使用：每个回归子进程执行一次。边界：只验收离线数值与编码证据。

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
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
	EnvelopeAreaGrid2          float64 `json:"envelopeAreaGrid2,omitempty"`
	OccupiedAreaGrid2          float64 `json:"occupiedAreaGrid2,omitempty"`
	BuildingFootprintAreaGrid2 float64 `json:"buildingFootprintAreaGrid2,omitempty"`
	EnvelopeAspectRatio        float64 `json:"envelopeAspectRatio,omitempty"`
	TowerCount                 int     `json:"towerCount,omitempty"`
	// GridLayout 职责：记录逐区的编码尺寸和实际占地。使用：面积、空隙及矩形对照。边界：多区局部网格不合成一个宽高。
	GridLayout *verifiedGridLayout `json:"gridLayout,omitempty"`
	// ShapeAspectLimit、ShapeAccepted 职责：记录获选方案生效的形状门槛和结论。使用：区分近方形与连续生产带特例。边界：缺少策略证据时无法通过。
	ShapeAspectLimit float64 `json:"shapeAspectLimit,omitempty"`
	ShapeAccepted    *bool   `json:"shapeAccepted,omitempty"`
	// ProductionRates、BoundaryRates 职责：记录每分钟配置产能及对外计划流量。使用：按产线或物料比较。边界：均为离线证据。
	ProductionRates []verifiedProductionRate   `json:"productionRates,omitempty"`
	BoundaryRates   map[string]map[int]float64 `json:"boundaryRates,omitempty"`
	// DistributorCount 职责：记录已解码的配送器数量。使用：配送模式验收。边界：单独计数，不计入物流塔。
	DistributorCount   int           `json:"distributorCount,omitempty"`
	EntityCount        int           `json:"entityCount,omitempty"`
	EntityCountsByItem map[int16]int `json:"entityCountsByItem,omitempty"`
	VerifiedMachines   int           `json:"verifiedMachines,omitempty"`
	BlueprintBytes     int           `json:"blueprintBytes,omitempty"`
	AreaCount          int           `json:"areaCount,omitempty"`
	WinnerCandidateID  string        `json:"winnerCandidateId,omitempty"`
	CoordinateSpace    string        `json:"coordinateSpace,omitempty"`
	// SurfacePlan 职责：保留实际锚点与原生纬带。使用：按回归用例核对放置区域。边界：平面结果缺省。
	SurfacePlan    *build.SurfacePlan `json:"surfacePlan,omitempty"`
	DensityApplied *bool              `json:"densityApplied,omitempty"`
	AuditPassed    []string           `json:"auditPassed,omitempty"`
	// Options 职责：汇报可选设施及配置的最终证据。使用：回归对照。边界：生成未返回蓝图时缺省。
	Options *verifiedOptions `json:"options,omitempty"`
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
	if row.InputCapacityMS == nil || !(*row.InputCapacityMS >= 0 && *row.InputCapacityMS <= 10000) {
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

// verifyPublishedBlueprint 职责：核对发布蓝图及其报告。使用：生成成功后。边界：失败时保留已取得的诊断。
// 逻辑流：1. 严格解码并核对来源和布局度量 => 2. 验证物流、密度及坐标域 => 3. 以最终制造实体复算配置产能。
func verifyPublishedBlueprint(plan quant.Result, result build.Result, row *caseResult) error {
	row.WinnerCandidateID, row.BlueprintBytes = result.WinnerCandidateID, len(result.Blueprint)
	document, err := blueprint.Decode(result.Blueprint, true)
	if err != nil {
		return err
	}
	row.EntityCount, row.AreaCount = len(document.Buildings), len(document.Areas)
	row.EntityCountsByItem = document.Summary.ItemCounts
	row.TowerCount = row.EntityCountsByItem[2103] + row.EntityCountsByItem[2104]
	row.DistributorCount = row.EntityCountsByItem[2107]
	row.SurfacePlan = result.SurfacePlan
	if !document.ChecksumValid || row.EntityCount == 0 || row.EntityCount != result.BuildingCount ||
		row.AreaCount == 0 || row.AreaCount != result.Areas || plan.PlanID == "" || result.SourcePlanID != plan.PlanID {
		return fmt.Errorf("编码校验、实体、区域计数或方案来源不一致")
	}
	if result.Statistics == nil || result.Statistics.Space == nil || result.LogisticsSummary == nil {
		return fmt.Errorf("缺少发布布局度量")
	}
	stats := result.Statistics
	if stats.BuildingCount != row.EntityCount || stats.PlanID != plan.PlanID || stats.DataVersion != plan.DataVersion ||
		len(stats.Buildings) != len(row.EntityCountsByItem) {
		return fmt.Errorf("建筑统计的总数、原型分类或方案来源不一致")
	}
	counted := make(map[int]bool, len(stats.Buildings))
	for _, group := range stats.Buildings {
		if counted[group.ItemID] || group.Count <= 0 || row.EntityCountsByItem[int16(group.ItemID)] != group.Count ||
			int(int16(group.ItemID)) != group.ItemID {
			return fmt.Errorf("原型 %d 的建筑统计与解码记录不一致", group.ItemID)
		}
		counted[group.ItemID] = true
	}
	space := stats.Space
	row.EnvelopeAreaGrid2, row.OccupiedAreaGrid2 = space.EnvelopeAreaGrid2, space.OccupiedAreaGrid2
	row.BuildingFootprintAreaGrid2 = space.BuildingFootprintAreaGrid2
	metrics := result.LogisticsSummary.Metrics
	row.EnvelopeAspectRatio = metrics.EnvelopeAspectRatio
	var envelope float64
	for i, area := range document.Areas {
		if int(area.Index) != i || area.Height <= 0 || area.Width <= 0 {
			return fmt.Errorf("编码区域 %d 的编号或尺寸无效", i)
		}
		envelope += float64(area.Width) * float64(area.Height)
	}
	if space.AreaCount != row.AreaCount || space.EnvelopeAreaGrid2 != envelope || metrics.EnvelopeArea != envelope ||
		!positive(row.OccupiedAreaGrid2) || space.OccupiedAreaGrid2 != metrics.FootprintArea ||
		!positive(row.BuildingFootprintAreaGrid2) || !positive(row.EnvelopeAspectRatio) || row.EnvelopeAspectRatio < 1 || metrics.RouteCrossings != 0 {
		return fmt.Errorf("布局包络、占地、区域或路线交叉数据异常")
	}
	density, err := build.NormalizeDensity(row.Case.Density)
	if err != nil {
		return err
	}
	layout, err := build.NormalizeSurfaceLayout(&row.Case.Surface)
	if err != nil {
		return err
	}
	if err := verifyRuleAudit(plan, result, layout, density, row); err != nil {
		return err
	}
	if err := verifySurface(document, result, layout); err != nil {
		return err
	}
	if err := verifyGridLayout(document, result, row); err != nil {
		return err
	}
	if err := verifyDensity(plan, result, density, row); err != nil {
		return err
	}
	if err := verifyLogistics(plan, document.Buildings, result.LogisticsSummary, row); err != nil {
		return err
	}
	if err := verifyMachines(plan, result, document.Buildings, row); err != nil {
		return err
	}
	return verifyOptions(plan, result, document.Buildings, row)
}

// verifyRuleAudit 职责：校验坐标域和最终几何规则的公开证据。使用：解码后。边界：硬规则必须通过，游戏运行与关闭供电时的覆盖仍属未核验。
func verifyRuleAudit(plan quant.Result, result build.Result, layout *build.SurfaceLayout, density string, row *caseResult) error {
	audit := result.RuleAudit
	if audit == nil || plan.DataVersion == "" || audit.QuantDataVersion != plan.DataVersion ||
		audit.Profile.Version == "" || audit.Profile.GameVersion == "" || audit.Coverage != "partial-numeric" {
		return fmt.Errorf("缺少匹配量化数据及规则版本的数值审计")
	}
	row.CoordinateSpace = audit.CoordinateSpace
	coordinateSpace := "equatorial-tangent"
	if layout != nil {
		coordinateSpace = "planet-surface"
	}
	if audit.CoordinateSpace != coordinateSpace {
		return fmt.Errorf("坐标域 %q 与请求要求的 %q 不符", audit.CoordinateSpace, coordinateSpace)
	}
	statuses := make(map[string]string, len(audit.Checks))
	for _, check := range result.RuleAudit.Checks {
		if _, exists := statuses[check.RuleID]; exists || (check.Status != "passed" && check.Status != "unverified") {
			return fmt.Errorf("最终规则 %q 重复或状态 %q 无效", check.RuleID, check.Status)
		}
		statuses[check.RuleID] = check.Status
		if check.Status == "passed" {
			row.AuditPassed = append(row.AuditPassed, check.RuleID)
		}
	}
	requiredRules := []string{"final-references", "pasted-connection-slots", "static-build-colliders",
		"station-spacing-ports", "belt-distance-occupancy", "inserter-slot-geometry",
		"splitter-conservative-clearance", "power-node-spacing"}
	if density == "dense" {
		requiredRules = append(requiredRules, "storage-roof-clearance")
	}
	// 部分密铺候选仍使用普通带间规则。只在报告采用单次粘贴规则时要求配套节点证明。
	if strings.HasSuffix(audit.Profile.Version, "-dense-single-paste") {
		if density != "dense" {
			return fmt.Errorf("普通布局报告了密铺单次粘贴规则")
		}
		requiredRules = append(requiredRules, "dense-blueprint-belt-nodes")
	} else if statuses["dense-blueprint-belt-nodes"] == "passed" {
		return fmt.Errorf("带节点通过记录与规则配置版本不符")
	}
	powerStatus := "passed"
	if row.Case.Setting.NeedPower != nil && !*row.Case.Setting.NeedPower {
		powerStatus = "unverified"
	}
	if statuses["power-coverage"] != powerStatus || statuses["game-placement-runtime"] != "unverified" {
		return fmt.Errorf("供电或游戏运行规则的审计状态不符")
	}
	for _, required := range requiredRules {
		if statuses[required] != "passed" {
			return fmt.Errorf("缺少已通过的硬规则 %s", required)
		}
	}
	return nil
}

// positive 职责：核对报告的真实正数。使用：空间指标；边界：拒绝无穷大及 NaN。
func positive(value float64) bool { return value > 0 && !math.IsInf(value, 0) }
