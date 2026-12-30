package blueprint

// 文件职责：实现量化求解和布局任务入口。使用：保留精确产率和显式参数。边界：计划只在宿主内存中保存，不向模型返回完整蓝图。

import (
	"DysonSphereBox/agent/tasks"
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"DysonSphereBox/agent/toolkit"
	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/quant"
)

// blueprintTargetArg 职责：solve_production 目标参数；使用：解析物品与目标产量；边界：item 与 itemId 至少提供一个。
type blueprintTargetArg struct {
	// Item 职责：物品名称或口语别名；使用：解析为数据集物品；边界：歧义时返回候选。
	Item string `json:"item"`
	// ItemID 职责：精确物品 ID；使用：跳过名称解析；边界：必须存在于原版数据集。
	ItemID int `json:"itemId"`
	// RatePerMinute 职责：每分钟目标产量；使用：量化目标；边界：大于 0 且有限。
	RatePerMinute float64 `json:"ratePerMinute"`
	// RateExact 职责：精确每分钟目标产量文本；使用：无损入参；边界：非空时优先于 RatePerMinute。
	RateExact string `json:"rateExact"`
}

// SolveArgs 职责：solve_production 参数；使用：量化求解；边界：仅支持原版数据集。
type SolveArgs struct {
	// Targets 职责：目标列表；使用：量化输入；边界：1～20 项。
	Targets []blueprintTargetArg `json:"targets"`
	// Dataset 职责：数据集键；使用：校验原版；边界：仅支持 Vanilla。
	Dataset string `json:"dataset"`
	// SmelterLevel、AssemblerLevel、LabLevel、ChemicalLevel 按设施档位选择同类型配方，缺省为一级。
	SmelterLevel   *int `json:"smelterLevel"`
	AssemblerLevel *int `json:"assemblerLevel"` // AssemblerLevel 组装机档位，缺省时沿用默认值。
	LabLevel       *int `json:"labLevel"`       // LabLevel 研究站等级，与堆叠层数分开校验。
	ChemicalLevel  *int `json:"chemicalLevel"`  // ChemicalLevel 化工厂档位，超出配方支持范围时不强制替换。
	// ProductionMode 和 IncreasePoints 控制全局喷涂；不支持该模式的配方不喷涂。
	ProductionMode *int `json:"productionMode"`
	IncreasePoints *int `json:"increasePoints"` // IncreasePoints 增产点数，须与喷涂模式兼容。
	// MaxLays 同时控制量化研究站堆叠及后续蓝图布局，缺省为三层。
	MaxLays *int `json:"maxLays"`
}

// GenerationArgs 职责：start_blueprint_generation 参数；使用：创建异步生成任务；边界：planId 来自 solve_production。
type GenerationArgs struct {
	// PlanID 职责：量化方案指纹；使用：定位缓存方案；边界：必填。
	PlanID string `json:"planId"`
	// Mode 职责：生成模式；使用：layout 模式 1～4；边界：默认 1。
	Mode int `json:"mode"`
	// Density 职责：布局密度；使用：standard/dense；边界：默认 standard。
	Density string `json:"density"`
	// Name 职责：蓝图标题；使用：生成请求 name；边界：为空自动命名。
	Name string `json:"name"`
	// SaveName 职责：保存名称；使用：生成成功后自动保存；边界：为空不自动保存。
	SaveName string `json:"saveName"`
	// ParentID 职责：蓝图库目录；使用：保存位置；边界：为空表示根目录。
	ParentID string `json:"parentId"`
	// 以下字段映射工作台布局选项，缺省沿用工作台默认值。
	BeltLv                   *int  `json:"beltLv"`
	InserterLv               *int  `json:"inserterLv"`               // InserterLv 分拣器等级，显式零值不能视为省略。
	NeedPower                *bool `json:"needPower"`                // NeedPower 显式供电偏好，省略时使用引擎默认值。
	EnableFlowMonitor        bool  `json:"enableFlowMonitor"`        // EnableFlowMonitor 请求添加流量监测。
	EnableIntermediateBuffer bool  `json:"enableIntermediateBuffer"` // EnableIntermediateBuffer 允许使用中间缓冲方案。
	RequestStationWarpers    bool  `json:"requestStationWarpers"`    // RequestStationWarpers 仅在星际物流塔布局中请求翘曲器。
	StationInputPilerLevel   *int  `json:"stationInputPilerLevel"`   // StationInputPilerLevel 物流站输出层数，按布局模式核验。
	// SurfaceMode、LatitudeZone、ExpandAdjacent 控制球面布置；纬带仅用于超密度。
	SurfaceMode    string `json:"surfaceMode"`
	LatitudeZone   string `json:"latitudeZone"`   // LatitudeZone 球面布局纬度带，仅接收工作台支持值。
	ExpandAdjacent *bool  `json:"expandAdjacent"` // ExpandAdjacent 是否允许扩展到邻近纬度带。
	// 平面专属参数只允许普通密度且使用 planar 时设置。
	MaxMachineInALine *int `json:"maxMachineInALine"`
	BlockWidthLimit   *int `json:"blockWidthLimit"` // BlockWidthLimit 平面布局宽度限制，缺省时继承设置。
	MergeType         *int `json:"mergeType"`       // MergeType 平面布局合并方式。
}

// ToolSolveProduction 职责：校验量化目标。使用：将生产需求交给原生工厂服务。边界：按蓝图权限管理，最多 20 项。
func (s Tools) ToolSolveProduction() toolkit.Handler {
	return toolkit.Adapt(s.write(s.Factory != nil && s.Host.Remember != nil, "量化服务不可用"), func(input *SolveArgs) error {
		datasetKey := strings.TrimSpace(input.Dataset)
		if datasetKey == "" {
			datasetKey = "Vanilla"
		}
		if !quant.IsVanillaDatasetKey(datasetKey) {
			return errors.New("一期仅支持原版 Vanilla 数据集")
		}
		if len(input.Targets) == 0 {
			return errors.New("targets 至少需要一个目标")
		}
		if len(input.Targets) > 20 {
			return errors.New("targets 最多支持 20 个目标")
		}
		return nil
	}, s.solve, nil)
}

// solve 职责：解析物品和精确速率并保存可复核的量化计划。使用：通过校验后执行。边界：服务只收到有效的原版数据集请求。
func (s Tools) solve(ctx context.Context, input SolveArgs) (map[string]any, error) {
	dataset, err := quant.LoadVanillaDataset("Vanilla")
	if err != nil {
		return nil, err
	}
	targets := make([]quant.Target, 0, len(input.Targets))
	for index, item := range input.Targets {
		if strings.TrimSpace(item.Item) == "" && item.ItemID <= 0 {
			return nil, fmt.Errorf("第 %d 个目标必须提供 item 或 itemId", index+1)
		}
		resolved, resolveErr := ResolveItem(dataset, item.Item, item.ItemID)
		if resolveErr != nil {
			return nil, resolveErr
		}
		rateExact := strings.TrimSpace(item.RateExact)
		rate := item.RatePerMinute
		if rateExact == "" {
			if math.IsNaN(rate) || math.IsInf(rate, 0) || rate <= 0 {
				return nil, fmt.Errorf("第 %d 个目标的 ratePerMinute 必须大于 0", index+1)
			}
			if rate > 1e9 {
				return nil, fmt.Errorf("第 %d 个目标的 ratePerMinute 超出允许范围", index+1)
			}
			rateExact = strconv.FormatFloat(rate, 'f', -1, 64)
		} else if rate < 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
			return nil, fmt.Errorf("第 %d 个目标的 ratePerMinute 无效", index+1)
		}
		targets = append(targets, quant.Target{ItemID: resolved.ID, RatePerMinute: rate, RateExact: rateExact})
	}
	request := DefaultSolveRequest(targets, dataset)
	if err := ApplyProductionOptions(&request, dataset, input); err != nil {
		return nil, err
	}
	response := s.Factory.Solve(request)
	if err := StatusError(response.Status); err != nil {
		return nil, err
	}
	if response.Data == nil {
		return nil, errors.New("量化求解未返回结果")
	}
	s.Host.Remember(*response.Data, int(request.Settings.StackResearchLab))
	summary := SummarizePlan(dataset, *response.Data)
	summary["maxLays"] = request.Settings.StackResearchLab
	return summary, nil
}

// ToolStartBlueprintGeneration 职责：检查计划标识后准备布局。使用：立即返回任务句柄。边界：参数无效时不替换原任务。
func (s Tools) ToolStartBlueprintGeneration() toolkit.Handler {
	opts := s.write(s.Factory != nil && s.Host.Lookup != nil && s.Host.Start != nil, "量化服务不可用")
	return toolkit.Adapt(opts, func(in *GenerationArgs) error {
		in.PlanID = strings.TrimSpace(in.PlanID)
		if in.PlanID == "" {
			return errors.New("planId 不能为空，请先调用 solve_production")
		}
		return nil
	}, s.generate, nil)
}

// generate 职责：依据当前缓存计划构造冻结请求。使用：提交给宿主运行。边界：不自行启动后台协程。
func (s Tools) generate(ctx context.Context, input GenerationArgs) (tasks.TaskResult, error) {
	mode := input.Mode
	if mode == 0 {
		mode = 1
	}
	if mode < 1 || mode > 4 {
		return tasks.TaskResult{}, errors.New("mode 必须为 1 到 4")
	}
	density, err := build.NormalizeDensity(strings.ToLower(strings.TrimSpace(input.Density)))
	if err != nil {
		return tasks.TaskResult{}, errors.New("density 只能为 standard 或 dense")
	}
	plan, maxLays, ok := s.Host.Lookup(input.PlanID)
	if !ok {
		return tasks.TaskResult{}, errors.New("方案不存在或已过期，请先调用 solve_production 重新量化")
	}
	setting, surface, err := GenerationOptions(input, mode, density, maxLays)
	if err != nil {
		return tasks.TaskResult{}, err
	}
	name := ""
	if trimmed := strings.TrimSpace(input.Name); trimmed != "" {
		name = SanitizeName(trimmed)
	} else if dataset, loadErr := quant.LoadVanillaDataset("Vanilla"); loadErr == nil {
		name = AutoName(dataset, plan)
	} else {
		name = "量化产线"
	}
	saveName := ""
	if trimmed := strings.TrimSpace(input.SaveName); trimmed != "" {
		saveName = SanitizeName(trimmed)
	}
	parentID := strings.TrimSpace(input.ParentID)
	if len([]rune(parentID)) > 200 {
		return tasks.TaskResult{}, errors.New("parentId 不能超过 200 字符")
	}
	return s.Host.Start(ctx, Job{PlanID: input.PlanID, SaveName: saveName, ParentID: parentID, Request: build.Request{
		Plan: plan, Mode: mode, Density: density, Setting: setting, Name: name, SurfaceLayout: surface,
	}})
}
