package agent

// 文件职责：实现量化求解、异步蓝图生成、任务查询/取消与生成蓝图保存工具 Handler。
// 使用：工具注册表按蓝图写入权限域注册；模型通过 MCP 完成口语化蓝图生成与保存。
// 边界：不直接执行布局算法或写文件；复用 factory.Service、EnvironmentManagerService 与进程内任务存储。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"

	agentConstant "DysonSphereBox/constant/agent"
	agentMCP "DysonSphereBox/helper/agent/mcp"
	agentToolkit "DysonSphereBox/helper/agent/toolkit"
	"DysonSphereBox/helper/blueprint/build"
	factoryContract "DysonSphereBox/helper/factory/contract"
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

// solveProductionArgs 职责：solve_production 参数；使用：量化求解；边界：仅支持原版数据集。
type solveProductionArgs struct {
	// Targets 职责：目标列表；使用：量化输入；边界：1～20 项。
	Targets []blueprintTargetArg `json:"targets"`
	// Dataset 职责：数据集键；使用：校验原版；边界：仅支持 Vanilla。
	Dataset string `json:"dataset"`
}

// startBlueprintGenerationArgs 职责：start_blueprint_generation 参数；使用：创建异步生成任务；边界：planId 来自 solve_production。
type startBlueprintGenerationArgs struct {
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
}

// taskIDArgs 职责：仅含 taskId 的参数；使用：任务查询与取消；边界：必填。
type taskIDArgs struct {
	// TaskID 职责：异步任务标识；使用：定位任务；边界：必填。
	TaskID string `json:"taskId"`
}

// saveGeneratedBlueprintArgs 职责：save_generated_blueprint 参数；使用：保存或重试保存生成蓝图；边界：name/parentId 为空沿用任务记录。
type saveGeneratedBlueprintArgs struct {
	// TaskID 职责：异步任务标识；使用：定位已生成的蓝图；边界：必填。
	TaskID string `json:"taskId"`
	// Name 职责：保存名称；使用：覆盖默认保存名；边界：可为空。
	Name string `json:"name"`
	// ParentID 职责：保存目录；使用：覆盖任务目录；边界：可为空。
	ParentID string `json:"parentId"`
}

// createBlueprintFolderArgs 职责：create_blueprint_folder 参数；使用：创建蓝图文件夹；边界：parentId 为空表示根目录，name 最长 100 字符。
type createBlueprintFolderArgs struct {
	// ParentID 职责：父文件夹 ID；使用：CreateBlueprintFolder；边界：为空表示根目录。
	ParentID string `json:"parentId"`
	// Name 职责：新文件夹名称；使用：CreateBlueprintFolder；边界：必填，最长 100 字符。
	Name string `json:"name"`
}

// renameBlueprintArgs 职责：rename_blueprint_item 参数；使用：重命名蓝图或文件夹；边界：itemId 与 name 必填。
type renameBlueprintArgs struct {
	// ItemID 职责：蓝图或文件夹 ID；使用：RenameBlueprintItem；边界：必填，需来自列表查询。
	ItemID string `json:"itemId"`
	// Name 职责：新名称；使用：RenameBlueprintItem；边界：必填，最长 100 字符。
	Name string `json:"name"`
}

// moveBlueprintArgs 职责：move_blueprint_item 参数；使用：移动蓝图或文件夹；边界：itemId 必填，targetParentId 为空表示根目录。
type moveBlueprintArgs struct {
	// ItemID 职责：蓝图或文件夹 ID；使用：MoveBlueprintItem；边界：必填，需来自列表查询。
	ItemID string `json:"itemId"`
	// TargetParentID 职责：目标父文件夹 ID；使用：MoveBlueprintItem；边界：为空表示根目录。
	TargetParentID string `json:"targetParentId"`
}

// blueprintItemAliases 职责：维护口语化物品别名到数据集标准名称的映射；使用：resolveBlueprintItem；边界：键已去除空白并转为小写。
var blueprintItemAliases = map[string]string{
	"蓝糖": "电磁矩阵", "红糖": "能量矩阵", "黄糖": "结构矩阵", "紫糖": "信息矩阵", "绿糖": "引力矩阵", "白糖": "宇宙矩阵",
	"蓝矩阵": "电磁矩阵", "红矩阵": "能量矩阵", "黄矩阵": "结构矩阵", "紫矩阵": "信息矩阵", "绿矩阵": "引力矩阵", "白矩阵": "宇宙矩阵",
	"蓝色矩阵": "电磁矩阵", "红色矩阵": "能量矩阵", "黄色矩阵": "结构矩阵", "紫色矩阵": "信息矩阵", "绿色矩阵": "引力矩阵", "白色矩阵": "宇宙矩阵",
	"铁": "铁矿", "铁矿石": "铁矿", "铜": "铜矿", "铜矿石": "铜矿", "硅": "硅石", "硅矿石": "硅石", "钛": "钛石", "钛矿石": "钛石",
	"石头": "石矿", "煤": "煤矿", "煤矿石": "煤矿", "氢气": "氢", "重氢气": "重氢", "石油": "原油",
	"铁板": "铁块", "铜板": "铜块", "高纯硅": "高纯硅块", "钛板": "钛块", "石砖": "石材",
	"蓝带": "传送带", "黄带": "高速传送带", "绿带": "极速传送带", "蓝爪": "分拣器", "黄爪": "高速分拣器", "绿爪": "极速分拣器",
	"蓝炉": "电弧熔炉", "黄炉": "位面熔炉", "绿炉": "负熵熔炉",
	"蓝台": "制造台 Mk.I", "黄台": "制造台 Mk.II", "绿台": "制造台 Mk.III",
	"紫罐": "粒子容器", "绿马达": "电磁涡轮", "红马达": "电动机",
	"红引擎": "动力引擎", "绿引擎": "推进器", "蓝引擎": "加力推进器",
	"紫块": "钛晶石", "绿晶": "有机晶体", "蓝晶": "金刚石",
}

// toolSolveProduction 解析目标物品并执行量化求解。
// 使用：solve_production；边界：只支持原版 Vanilla 数据集，物品歧义时返回候选，不把完整 plan 返回给模型。
// @mcp:tool
// @mcp:name solve_production
// @mcp:description 按物品名称或常见别名与每分钟产量求解量化方案，返回 planId 与生产摘要；方案缓存用于后续蓝图生成
// @mcp:domain blueprint
// @mcp:access write
// @mcp:destructive false
// @mcp:schema schemaSolveProduction
func (s *AgentService) toolSolveProduction(ctx context.Context, args json.RawMessage) (any, error) {
	if !s.allowDomain(agentConstant.DomainBlueprint) {
		return nil, errors.New("蓝图写入工具未启用")
	}
	var input solveProductionArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	datasetKey := strings.TrimSpace(input.Dataset)
	if datasetKey == "" {
		datasetKey = "Vanilla"
	}
	if !quant.IsVanillaDatasetKey(datasetKey) {
		return nil, errors.New("一期仅支持原版 Vanilla 数据集")
	}
	if len(input.Targets) == 0 {
		return nil, errors.New("targets 至少需要一个目标")
	}
	if len(input.Targets) > 20 {
		return nil, errors.New("targets 最多支持 20 个目标")
	}
	if s.Deps.Factory == nil {
		return nil, errors.New("量化服务不可用")
	}
	dataset, err := quant.LoadVanillaDataset("Vanilla")
	if err != nil {
		return nil, err
	}
	targets := make([]quant.Target, 0, len(input.Targets))
	for index, item := range input.Targets {
		if strings.TrimSpace(item.Item) == "" && item.ItemID <= 0 {
			return nil, fmt.Errorf("第 %d 个目标必须提供 item 或 itemId", index+1)
		}
		resolved, resolveErr := resolveBlueprintItem(dataset, item.Item, item.ItemID)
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
	request := defaultSolveRequest(targets, dataset)
	response := s.Deps.Factory.Solve(request)
	if err := factoryStatusError(response.Status); err != nil {
		return nil, err
	}
	if response.Data == nil {
		return nil, errors.New("量化求解未返回结果")
	}
	s.rememberPlan(*response.Data)
	return summarizePlan(dataset, *response.Data), nil
}

// toolStartBlueprintGeneration 创建并启动异步蓝图生成任务。
// 使用：start_blueprint_generation；边界：先取消旧任务；声明 Tasks 扩展的客户端收到任务句柄，否则降级返回旧任务摘要。
// @mcp:tool
// @mcp:name start_blueprint_generation
// @mcp:description 启动异步蓝图生成任务并立即返回任务句柄；任务完成后会自动收到系统任务通知，无需反复查询进度；需要人工复查时可用 get_blueprint_generation，保存或重试保存使用 save_generated_blueprint
// @mcp:domain blueprint
// @mcp:access write
// @mcp:destructive false
// @mcp:schema schemaStartBlueprintGeneration
func (s *AgentService) toolStartBlueprintGeneration(ctx context.Context, args json.RawMessage) (any, error) {
	if !s.allowDomain(agentConstant.DomainBlueprint) {
		return nil, errors.New("蓝图写入工具未启用")
	}
	var input startBlueprintGenerationArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	planID := strings.TrimSpace(input.PlanID)
	if planID == "" {
		return nil, errors.New("planId 不能为空，请先调用 solve_production")
	}
	if s.Deps.Factory == nil {
		return nil, errors.New("量化服务不可用")
	}
	mode := input.Mode
	if mode == 0 {
		mode = 1
	}
	if mode < 1 || mode > 4 {
		return nil, errors.New("mode 必须为 1 到 4")
	}
	density, err := build.NormalizeDensity(strings.ToLower(strings.TrimSpace(input.Density)))
	if err != nil {
		return nil, errors.New("density 只能为 standard 或 dense")
	}
	plan, ok := s.cachedPlan(planID)
	if !ok {
		return nil, errors.New("方案不存在或已过期，请先调用 solve_production 重新量化")
	}
	name := ""
	if trimmed := strings.TrimSpace(input.Name); trimmed != "" {
		name = sanitizeBlueprintName(trimmed)
	} else if dataset, loadErr := quant.LoadVanillaDataset("Vanilla"); loadErr == nil {
		name = autoBlueprintName(dataset, plan)
	} else {
		name = "量化产线"
	}
	saveName := ""
	if trimmed := strings.TrimSpace(input.SaveName); trimmed != "" {
		saveName = sanitizeBlueprintName(trimmed)
	}
	parentID := strings.TrimSpace(input.ParentID)
	if len([]rune(parentID)) > 200 {
		return nil, errors.New("parentId 不能超过 200 字符")
	}
	// 新生成开始前取消旧任务，底层生成器会取消上一次生成。
	for _, canceledID := range s.tasks.cancelAll() {
		s.emitTaskUpdated(canceledID)
	}
	taskID := s.nextID("task")
	ownerSessionID := agentMCP.AgentSessionIDFromContext(ctx)
	ownerMCPID := agentMCP.TaskOwnerIDFromContext(ctx)
	s.tasks.add(&blueprintTask{
		ID: taskID, PlanID: planID, Name: name, SaveName: saveName, ParentID: parentID,
		Mode: mode, Density: density, Status: agentConstant.TaskQueued, Message: "已创建蓝图生成任务",
		OwnerSessionID: ownerSessionID, OwnerMCPID: ownerMCPID,
	})
	s.registerTaskNotice(taskID, ownerSessionID, agentMCP.AgentGroupIDFromContext(ctx), ownerMCPID)
	s.emitTaskUpdated(taskID)
	current, exists := s.tasks.get(taskID)
	if !exists {
		current = blueprintTask{
			ID: taskID, PlanID: planID, Name: name, SaveName: saveName, ParentID: parentID,
			Mode: mode, Density: density, Status: agentConstant.TaskQueued, Message: "已创建蓝图生成任务",
			OwnerSessionID: ownerSessionID, OwnerMCPID: ownerMCPID,
		}
	}
	result := agentMCP.TaskResult{Task: current.toTaskDetailed(), Fallback: current.taskView()}
	go s.runBlueprintGeneration(taskID, plan, mode, density, name, saveName, parentID)
	return result, nil
}

// blueprintTaskVisibleToContext 判断聊天会话是否有权访问任务。
// 使用：兼容工具与蓝图保存工具；边界：工具调用上下文缺失会话标识时兼容放行，已记录归属时校验一致。
func blueprintTaskVisibleToContext(ctx context.Context, task blueprintTask) bool {
	sessionID := agentMCP.AgentSessionIDFromContext(ctx)
	if sessionID == "" || task.OwnerSessionID == "" {
		return true
	}
	return sessionID == task.OwnerSessionID
}

// toolGetBlueprintGeneration 查询异步蓝图任务摘要。
// 使用：get_blueprint_generation（兼容/复查）；边界：任务不存在、已过期或无权限返回明确错误。
// @mcp:tool
// @mcp:name get_blueprint_generation
// @mcp:description 兼容与人工复查：查询异步蓝图生成任务当前摘要（不含完整蓝图文本）；任务进行中无需轮询，终态会自动通知
// @mcp:domain read
// @mcp:access read
// @mcp:schema schemaTaskID
func (s *AgentService) toolGetBlueprintGeneration(ctx context.Context, args json.RawMessage) (any, error) {
	var input taskIDArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	taskID := strings.TrimSpace(input.TaskID)
	if taskID == "" {
		return nil, errors.New("taskId 不能为空")
	}
	task, ok := s.tasks.get(taskID)
	s.processRetiredTasks()
	if !ok || !blueprintTaskVisibleToContext(ctx, task) {
		return nil, errors.New("蓝图任务不存在或已过期")
	}
	return task.taskView(), nil
}

// toolCancelBlueprintGeneration 取消异步蓝图任务。
// 使用：cancel_blueprint_generation；边界：底层生成无法立即中止，仅标记任务取消并丢弃结果。
// @mcp:tool
// @mcp:name cancel_blueprint_generation
// @mcp:description 取消异步蓝图生成任务并丢弃结果
// @mcp:domain blueprint
// @mcp:access write
// @mcp:destructive false
// @mcp:schema schemaTaskID
func (s *AgentService) toolCancelBlueprintGeneration(ctx context.Context, args json.RawMessage) (any, error) {
	if !s.allowDomain(agentConstant.DomainBlueprint) {
		return nil, errors.New("蓝图写入工具未启用")
	}
	var input taskIDArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	taskID := strings.TrimSpace(input.TaskID)
	if taskID == "" {
		return nil, errors.New("taskId 不能为空")
	}
	task, ok := s.tasks.get(taskID)
	if !ok || !blueprintTaskVisibleToContext(ctx, task) {
		return nil, errors.New("蓝图任务不存在或已过期")
	}
	_, changed := s.tasks.cancel(taskID)
	if changed {
		s.emitTaskUpdated(taskID)
	}
	updated, ok := s.tasks.get(taskID)
	if !ok {
		return nil, errors.New("蓝图任务不存在或已过期")
	}
	return updated.taskView(), nil
}

// toolSaveGeneratedBlueprint 保存或重试保存已生成的蓝图。
// 使用：save_generated_blueprint；边界：不返回或记录完整蓝图文本；保存成功后释放任务内存中的蓝图文本。
// @mcp:tool
// @mcp:name save_generated_blueprint
// @mcp:description 将已生成的蓝图任务保存到本地资源库；保存失败后可用同一 taskId 重试
// @mcp:domain blueprint
// @mcp:access write
// @mcp:destructive true
// @mcp:schema schemaSaveGeneratedBlueprint
func (s *AgentService) toolSaveGeneratedBlueprint(ctx context.Context, args json.RawMessage) (any, error) {
	if !s.allowDomain(agentConstant.DomainBlueprint) {
		return nil, errors.New("蓝图写入工具未启用")
	}
	var input saveGeneratedBlueprintArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	taskID := strings.TrimSpace(input.TaskID)
	if taskID == "" {
		return nil, errors.New("taskId 不能为空")
	}
	task, ok := s.tasks.get(taskID)
	if !ok || !blueprintTaskVisibleToContext(ctx, task) {
		return nil, errors.New("蓝图任务不存在或已过期")
	}
	if task.Saved && strings.TrimSpace(input.Name) == "" && strings.TrimSpace(input.ParentID) == "" {
		return task.taskView(), nil
	}
	if task.Status != agentConstant.TaskSucceeded && task.Status != agentConstant.TaskSaving {
		return nil, errors.New("蓝图任务尚未成功完成，无法保存")
	}
	if task.Canceled {
		return nil, errors.New("蓝图任务已取消，无法保存")
	}
	if strings.TrimSpace(task.Blueprint) == "" {
		return nil, errors.New("蓝图内容已释放或保存过，请重新生成")
	}
	name := strings.TrimSpace(input.Name)
	if name != "" {
		name = sanitizeBlueprintName(name)
	}
	updated, err := s.saveTaskBlueprint(taskID, name, strings.TrimSpace(input.ParentID))
	if err != nil {
		return nil, err
	}
	return updated.taskView(), nil
}

// toolCreateBlueprintFolder 在本地蓝图资源库中创建文件夹。
// 使用：create_blueprint_folder；边界：只创建客户端镜像目录，不写入游戏蓝图目录。
// @mcp:tool
// @mcp:name create_blueprint_folder
// @mcp:description 在本地蓝图资源库中创建文件夹；parentId 为空表示根目录，不会启用或删除现有蓝图
// @mcp:domain blueprint
// @mcp:access write
// @mcp:destructive false
// @mcp:schema schemaCreateBlueprintFolder
func (s *AgentService) toolCreateBlueprintFolder(ctx context.Context, args json.RawMessage) (any, error) {
	if !s.allowDomain(agentConstant.DomainBlueprint) {
		return nil, errors.New("蓝图写入工具未启用")
	}
	var input createBlueprintFolderArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	parentID := strings.TrimSpace(input.ParentID)
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return nil, errors.New("name 不能为空")
	}
	if len([]rune(name)) > 100 {
		return nil, errors.New("name 不能超过 100 字符")
	}
	if s.Deps.Environment == nil {
		return nil, errors.New("环境管理服务不可用")
	}
	result, err := s.Deps.Environment.CreateBlueprintFolder(parentID, name)
	if err != nil {
		return nil, err
	}
	return s.environmentOperationSummary(result), nil
}

// toolRenameBlueprintItem 重命名本地蓝图或文件夹。
// 使用：rename_blueprint_item；边界：已启用蓝图会同步迁移游戏侧文件，冲突或真实目录未确认时返回错误。
// @mcp:tool
// @mcp:name rename_blueprint_item
// @mcp:description 重命名本地蓝图资源库中的蓝图或文件夹；已启用蓝图会同步迁移游戏侧文件
// @mcp:domain blueprint
// @mcp:access write
// @mcp:destructive false
// @mcp:schema schemaRenameBlueprintItem
func (s *AgentService) toolRenameBlueprintItem(ctx context.Context, args json.RawMessage) (any, error) {
	if !s.allowDomain(agentConstant.DomainBlueprint) {
		return nil, errors.New("蓝图写入工具未启用")
	}
	var input renameBlueprintArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	itemID := strings.TrimSpace(input.ItemID)
	if itemID == "" {
		return nil, errors.New("itemId 不能为空，请先调用 list_blueprints 获取")
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return nil, errors.New("name 不能为空")
	}
	if len([]rune(name)) > 100 {
		return nil, errors.New("name 不能超过 100 字符")
	}
	if s.Deps.Environment == nil {
		return nil, errors.New("环境管理服务不可用")
	}
	result, err := s.Deps.Environment.RenameBlueprintItem(itemID, name)
	if err != nil {
		return nil, err
	}
	return s.environmentOperationSummary(result), nil
}

// toolMoveBlueprintItem 移动本地蓝图或文件夹。
// 使用：move_blueprint_item；边界：已启用蓝图会同步迁移游戏侧文件，不能移动到自身或子文件夹。
// @mcp:tool
// @mcp:name move_blueprint_item
// @mcp:description 移动本地蓝图资源库中的蓝图或文件夹到目标文件夹；已启用蓝图会同步迁移，不能移动到自身子目录
// @mcp:domain blueprint
// @mcp:access write
// @mcp:destructive false
// @mcp:schema schemaMoveBlueprintItem
func (s *AgentService) toolMoveBlueprintItem(ctx context.Context, args json.RawMessage) (any, error) {
	if !s.allowDomain(agentConstant.DomainBlueprint) {
		return nil, errors.New("蓝图写入工具未启用")
	}
	var input moveBlueprintArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	itemID := strings.TrimSpace(input.ItemID)
	if itemID == "" {
		return nil, errors.New("itemId 不能为空，请先调用 list_blueprints 获取")
	}
	targetParentID := strings.TrimSpace(input.TargetParentID)
	if s.Deps.Environment == nil {
		return nil, errors.New("环境管理服务不可用")
	}
	result, err := s.Deps.Environment.MoveBlueprintItem(itemID, targetParentID)
	if err != nil {
		return nil, err
	}
	return s.environmentOperationSummary(result), nil
}

// toolDeleteBlueprintItem 删除本地蓝图或文件夹。
// 使用：delete_blueprint_item；边界：已启用蓝图会先安全禁用，删除后不可恢复。
// @mcp:tool
// @mcp:name delete_blueprint_item
// @mcp:description 删除本地蓝图资源库中的蓝图或文件夹；已启用蓝图会先安全禁用，删除后不可恢复
// @mcp:domain blueprint
// @mcp:access write
// @mcp:destructive true
// @mcp:schema schemaItemID
func (s *AgentService) toolDeleteBlueprintItem(ctx context.Context, args json.RawMessage) (any, error) {
	if !s.allowDomain(agentConstant.DomainBlueprint) {
		return nil, errors.New("蓝图写入工具未启用")
	}
	var input itemIDArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	itemID := strings.TrimSpace(input.ItemID)
	if itemID == "" {
		return nil, errors.New("itemId 不能为空，请先调用 list_blueprints 获取")
	}
	if s.Deps.Environment == nil {
		return nil, errors.New("环境管理服务不可用")
	}
	result, err := s.Deps.Environment.DeleteBlueprintItem(itemID)
	if err != nil {
		return nil, err
	}
	return s.environmentOperationSummary(result), nil
}

// toolEnableBlueprint 启用本地蓝图并同步到游戏目录。
// 使用：enable_blueprint；边界：蓝图目录未确认或目标文件冲突时返回服务错误。
// @mcp:tool
// @mcp:name enable_blueprint
// @mcp:description 启用本地资源库中的指定蓝图并同步到游戏蓝图目录；目录未确认或目标冲突时失败
// @mcp:domain blueprint
// @mcp:access write
// @mcp:destructive false
// @mcp:schema schemaItemID
func (s *AgentService) toolEnableBlueprint(ctx context.Context, args json.RawMessage) (any, error) {
	if !s.allowDomain(agentConstant.DomainBlueprint) {
		return nil, errors.New("蓝图写入工具未启用")
	}
	var input itemIDArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	itemID := strings.TrimSpace(input.ItemID)
	if itemID == "" {
		return nil, errors.New("itemId 不能为空，请先调用 list_blueprints 获取")
	}
	if s.Deps.Environment == nil {
		return nil, errors.New("环境管理服务不可用")
	}
	result, err := s.Deps.Environment.EnableBlueprint(itemID)
	if err != nil {
		return nil, err
	}
	return s.environmentOperationSummary(result), nil
}

// toolDisableBlueprint 禁用本地蓝图并移除游戏侧同步文件。
// 使用：disable_blueprint；边界：游戏侧文件被外部修改时拒绝删除，避免覆盖玩家改动。
// @mcp:tool
// @mcp:name disable_blueprint
// @mcp:description 禁用本地资源库中的指定蓝图并移除游戏侧同步文件；游戏侧文件被修改时拒绝删除
// @mcp:domain blueprint
// @mcp:access write
// @mcp:destructive false
// @mcp:schema schemaItemID
func (s *AgentService) toolDisableBlueprint(ctx context.Context, args json.RawMessage) (any, error) {
	if !s.allowDomain(agentConstant.DomainBlueprint) {
		return nil, errors.New("蓝图写入工具未启用")
	}
	var input itemIDArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	itemID := strings.TrimSpace(input.ItemID)
	if itemID == "" {
		return nil, errors.New("itemId 不能为空，请先调用 list_blueprints 获取")
	}
	if s.Deps.Environment == nil {
		return nil, errors.New("环境管理服务不可用")
	}
	result, err := s.Deps.Environment.DisableBlueprint(itemID)
	if err != nil {
		return nil, err
	}
	return s.environmentOperationSummary(result), nil
}

// runBlueprintGeneration 在后台执行蓝图生成、拼接大蓝图并可选自动保存。
// 使用：start_blueprint_generation 启动的 goroutine；边界：任务取消或淘汰后丢弃结果，不修改业务引擎状态机。
func (s *AgentService) runBlueprintGeneration(taskID string, plan quant.Result, mode int, density, name, saveName, parentID string) {
	stopProgress := func() {}
	defer func() {
		if recovered := recover(); recovered != nil {
			s.protocolFailBlueprintTask(taskID, fmt.Sprintf("蓝图生成异常：%v", recovered))
		}
	}()
	defer func() { stopProgress() }()
	if _, ok := s.tasks.get(taskID); !ok {
		return
	}
	if !s.tasks.update(taskID, func(task *blueprintTask) {
		task.Status = agentConstant.TaskRunning
		task.Message = "正在生成蓝图"
	}) {
		s.emitTaskUpdated(taskID)
		return
	}
	s.emitTaskUpdated(taskID)
	observer, stop := s.startBlueprintProgress(taskID)
	stopProgress = stop
	response := s.Deps.Factory.GenerateObserved(context.Background(), build.Request{
		Plan:          plan,
		Mode:          mode,
		Density:       density,
		Setting:       defaultBlueprintSetting(),
		Name:          name,
		SurfaceLayout: defaultBlueprintSurface(density),
	}, taskID, observer)
	stopProgress()
	if err := factoryStatusError(response.Status); err != nil {
		s.failBlueprintTask(taskID, err.Error())
		return
	}
	if response.Data == nil {
		s.failBlueprintTask(taskID, "蓝图生成失败：未返回生成结果")
		return
	}
	if current, ok := s.tasks.get(taskID); !ok || current.Canceled {
		return
	}
	data := response.Data
	blueprintText := data.Blueprint
	if blueprintText == "" {
		if strings.TrimSpace(data.BlueprintRef) == "" {
			s.failBlueprintTask(taskID, "蓝图生成失败：未返回蓝图内容")
			return
		}
		text, readErr := s.readGeneratedBlueprint(data.BlueprintRef)
		if readErr != nil {
			s.failBlueprintTask(taskID, readErr.Error())
			return
		}
		blueprintText = text
	}
	if len(blueprintText) > agentConstant.MaxBlueprintBytes {
		s.failBlueprintTask(taskID, "生成的蓝图文本超过 64 MiB 上限，无法保存")
		return
	}
	warnings := make([]string, 0, min(len(data.Warnings), 20))
	for _, warning := range data.Warnings {
		if len(warnings) >= 20 {
			break
		}
		warnings = append(warnings, agentToolkit.Shorten(warning, 200))
	}
	length := data.BlueprintLength
	if length <= 0 {
		length = len(blueprintText)
	}
	hasSave := strings.TrimSpace(saveName) != ""
	if !s.tasks.update(taskID, func(task *blueprintTask) {
		task.BuildingCount = data.BuildingCount
		task.Areas = data.Areas
		task.Warnings = warnings
		task.Blueprint = blueprintText
		task.BlueprintRef = ""
		task.BlueprintLength = length
		task.SourcePlanID = data.SourcePlanID
		if hasSave {
			task.Status = agentConstant.TaskSaving
			task.Message = "蓝图已生成，正在保存到资源库"
			task.SaveName = saveName
			task.ParentID = parentID
		} else {
			task.Status = agentConstant.TaskSucceeded
			task.Message = "蓝图生成完成，尚未保存到资源库"
		}
	}) {
		s.emitTaskUpdated(taskID)
		return
	}
	s.emitTaskUpdated(taskID)
	if hasSave {
		_, _ = s.saveTaskBlueprint(taskID, saveName, parentID)
	}
}

// failBlueprintTask 将任务标记为业务失败并推送事件。
// 使用：生成或读取大蓝图等业务错误；边界：任务已取消或已被淘汰时静默跳过；MCP 映射为 completed + isError。
func (s *AgentService) failBlueprintTask(taskID, message string) {
	if s.tasks.update(taskID, func(task *blueprintTask) {
		task.Status = agentConstant.TaskFailed
		task.Message = message
	}) {
		s.emitTaskUpdated(taskID)
	}
}

// protocolFailBlueprintTask 将任务标记为协议/内部异常并推送事件。
// 使用：后台生成 panic 等非业务错误；边界：MCP 映射为 failed + JSON-RPC error。
func (s *AgentService) protocolFailBlueprintTask(taskID, message string) {
	if s.tasks.update(taskID, func(task *blueprintTask) {
		task.Status = agentConstant.TaskFailed
		task.ProtocolFailed = true
		task.Message = message
	}) {
		s.emitTaskUpdated(taskID)
	}
}

// saveTaskBlueprint 调用环境服务保存任务蓝图并记录结果。
// 使用：自动保存与 save_generated_blueprint；边界：保存失败会写入任务 SaveError 并保留蓝图文本以供重试。
func (s *AgentService) saveTaskBlueprint(taskID, name, parentID string) (blueprintTask, error) {
	task, ok := s.tasks.get(taskID)
	if !ok {
		return blueprintTask{}, errors.New("蓝图任务不存在或已过期")
	}
	if task.Canceled {
		return task, errors.New("蓝图任务已取消，无法保存")
	}
	if task.Status != agentConstant.TaskSucceeded && task.Status != agentConstant.TaskSaving {
		return task, errors.New("蓝图任务尚未成功完成，无法保存")
	}
	if strings.TrimSpace(task.Blueprint) == "" {
		if task.Saved {
			return task, nil
		}
		return task, errors.New("蓝图内容已释放，请重新生成")
	}
	saveName := strings.TrimSpace(name)
	if saveName == "" {
		saveName = strings.TrimSpace(task.SaveName)
	}
	if saveName == "" {
		saveName = strings.TrimSpace(task.Name)
	}
	if saveName == "" {
		return task, errors.New("蓝图名称不能为空")
	}
	if s.Deps.Environment == nil {
		return task, errors.New("环境管理服务不可用")
	}
	result, err := s.Deps.Environment.SaveGeneratedBlueprint(strings.TrimSpace(parentID), saveName, task.Blueprint)
	if err != nil {
		saveErr := err.Error()
		if updated, recorded := s.tasks.recordSave(taskID, "", saveErr, name, parentID); recorded {
			s.emitTaskUpdated(taskID)
			return updated, errors.New("保存蓝图失败：" + saveErr)
		}
		return task, errors.New("保存蓝图失败：" + saveErr)
	}
	itemID := ""
	if result.Blueprint != nil {
		itemID = result.Blueprint.ID
	}
	updated, recorded := s.tasks.recordSave(taskID, itemID, "", name, parentID)
	if !recorded {
		return task, errors.New("记录蓝图保存状态失败，任务可能已取消")
	}
	s.emitTaskUpdated(taskID)
	return updated, nil
}

// readGeneratedBlueprint 分片读取生成器暂存的大蓝图文本。
// 使用：生成结果 Blueprint 为空且 BlueprintRef 非空时；边界：总量超过 64 MiB 立即失败，不接受路径参数。
func (s *AgentService) readGeneratedBlueprint(ref string) (string, error) {
	var builder strings.Builder
	offset := 0
	for {
		response := s.Deps.Factory.ReadBlueprintChunk(factoryContract.ChunkRequest{Token: ref, Offset: offset})
		if err := factoryStatusError(response.Status); err != nil {
			return "", fmt.Errorf("读取生成蓝图失败：%w", err)
		}
		if response.Data == nil {
			return "", errors.New("读取生成蓝图失败：未返回分片数据")
		}
		if builder.Len()+len(response.Data.Text) > agentConstant.MaxBlueprintBytes {
			return "", errors.New("生成的蓝图文本超过 64 MiB 上限，无法读取")
		}
		builder.WriteString(response.Data.Text)
		if response.Data.Done {
			break
		}
		if response.Data.NextOffset <= offset {
			return "", errors.New("读取生成蓝图失败：分片偏移未前进")
		}
		offset = response.Data.NextOffset
	}
	if builder.Len() == 0 {
		return "", errors.New("读取生成蓝图失败：蓝图内容为空")
	}
	return builder.String(), nil
}

// factoryStatusError 将 factory 服务状态转换为中文错误。
// 使用：Solve/Generate/ReadBlueprintChunk 响应检查；边界：OK 或空 code 视为成功。
func factoryStatusError(status factoryContract.Status) error {
	if status.Code == "" || status.Code == "OK" {
		return nil
	}
	message := strings.TrimSpace(status.Message)
	if message == "" {
		message = "业务处理失败"
	}
	if suggestion := strings.TrimSpace(status.Suggestion); suggestion != "" && !strings.Contains(message, suggestion) {
		message += "；建议：" + suggestion
	}
	return fmt.Errorf("%s（%s）", message, status.Code)
}

// defaultSolveRequest 构造与工作台默认一致的量化请求。
// 使用：solve_production；边界：固定原版数据集、默认显示精度 2、研究站堆叠 3、自动球面成本权重。
func defaultSolveRequest(targets []quant.Target, dataset *quant.Dataset) quant.Request {
	fixedNum := 2
	proliferate := false
	space := 1.0
	schemes := make([]quant.RecipeScheme, len(dataset.Recipes))
	return quant.Request{
		Targets: targets,
		Dataset: "Vanilla",
		Scheme: quant.Scheme{
			ItemRecipeChoices: map[string]int{},
			SchemeForRecipe:   schemes,
			CostWeight:        quant.CostWeight{Space: &space, Power: 0},
		},
		Settings: quant.Settings{
			FixedNum:          &fixedNum,
			StackResearchLab:  3,
			ProliferateItself: &proliferate,
			MineralizeList:    map[string]bool{},
		},
	}
}

// defaultBlueprintSetting 返回工作台默认布局参数。
// 使用：start_blueprint_generation；边界：自动球面模式省略平面专属参数，混带固定关闭。
func defaultBlueprintSetting() build.Setting {
	needPower := true
	mix2 := false
	return build.Setting{
		BeltLv:                   1,
		InserterLv:               1,
		MaxLays:                  3,
		NeedPower:                &needPower,
		EnableFlowMonitor:        false,
		EnableIntermediateBuffer: false,
		RequestStationWarpers:    false,
		UseMixed:                 false,
		Mix2:                     &mix2,
		NeedCoaterNet:            false,
	}
}

// defaultBlueprintSurface 返回工作台默认球面布局参数。
// 使用：start_blueprint_generation；边界：dense 固定使用赤道选区，普通密度自动纬圈。
func defaultBlueprintSurface(density string) *build.SurfaceLayout {
	if density == "dense" {
		return &build.SurfaceLayout{
			Mode: "explicitTropic", GridSegment: 200, LatitudeGridIndex: 0, ExpandAdjacent: true, LatitudeZone: "equator",
		}
	}
	return &build.SurfaceLayout{Mode: "autoTropic", GridSegment: 200, LatitudeGridIndex: 0, ExpandAdjacent: true}
}

// summarizePlan 将量化结果裁剪为工具摘要。
// 使用：solve_production 返回；边界：不返回完整 plan，生产列表最多 40 条、原料/剩余最多 20 条。
func summarizePlan(dataset *quant.Dataset, plan quant.Result) map[string]any {
	const productionLimit = 40
	targets := make([]map[string]any, 0, len(plan.Targets))
	for _, target := range plan.Targets {
		entry := map[string]any{
			"itemId": target.ItemID, "item": itemName(dataset, target.ItemID),
			"ratePerMinute": target.RatePerMinute,
		}
		if target.Exact != nil && strings.TrimSpace(target.Exact.Decimal) != "" {
			entry["exactDecimal"] = target.Exact.Decimal
		}
		targets = append(targets, entry)
	}
	productions := make([]map[string]any, 0, min(len(plan.Productions), productionLimit))
	for index, production := range plan.Productions {
		if index >= productionLimit {
			break
		}
		recipeName := ""
		if recipeIndex, ok := dataset.RecipeByID[production.RecipeID]; ok && recipeIndex >= 0 && recipeIndex < len(dataset.Recipes) {
			recipeName = dataset.Recipes[recipeIndex].Name
		}
		productions = append(productions, map[string]any{
			"recipeId": production.RecipeID, "recipeName": recipeName,
			"mainItemId": production.MainItemID, "mainItem": itemName(dataset, production.MainItemID),
			"machineCount": production.MachineCount, "outputPerMinute": production.OutputCount,
			"productionMode": production.ProductionMode, "increasePoints": production.IncreasePoints,
		})
	}
	warnings := make([]string, 0, min(len(plan.Warnings), 20))
	for _, warning := range plan.Warnings {
		if len(warnings) >= 20 {
			break
		}
		warnings = append(warnings, agentToolkit.Shorten(warning, 200))
	}
	return map[string]any{
		"planId":           plan.PlanID,
		"targets":          targets,
		"machineCount":     plan.MachineCount,
		"powerMw":          plan.PowerMW,
		"productions":      productions,
		"productionsTotal": len(plan.Productions),
		"truncated":        len(plan.Productions) > productionLimit || len(plan.RawInputs) > 20 || len(plan.Leftovers) > 20,
		"rawInputs":        summarizeItemRates(dataset, plan.RawInputs, 20),
		"leftovers":        summarizeItemRates(dataset, plan.Leftovers, 20),
		"warnings":         warnings,
		"suggestedName":    autoBlueprintName(dataset, plan),
	}
}

// summarizeItemRates 转换物品速率摘要列表。
// 使用：计划原料与剩余副产物摘要；边界：最多 limit 条。
func summarizeItemRates(dataset *quant.Dataset, rates []quant.ItemRate, limit int) []map[string]any {
	items := make([]map[string]any, 0, min(len(rates), limit))
	for index, rate := range rates {
		if index >= limit {
			break
		}
		items = append(items, map[string]any{
			"itemId": rate.ItemID, "item": itemName(dataset, rate.ItemID), "ratePerMinute": rate.RatePerMinute,
		})
	}
	return items
}

// resolveBlueprintItem 按物品 ID、标准名称、口语别名与唯一子串解析目标物品。
// 使用：solve_production；边界：歧义返回候选名称列表，不擅自猜测。
func resolveBlueprintItem(dataset *quant.Dataset, name string, itemID int) (quant.Item, error) {
	if itemID > 0 {
		item, ok := dataset.ByID[itemID]
		if !ok {
			return quant.Item{}, fmt.Errorf("未找到物品 ID %d", itemID)
		}
		return item, nil
	}
	query := normalizeItemName(name)
	if query == "" {
		return quant.Item{}, errors.New("目标物品名称不能为空")
	}
	for _, item := range dataset.Items {
		if normalizeItemName(item.Name) == query {
			return item, nil
		}
	}
	if alias, ok := blueprintItemAliases[query]; ok {
		target := normalizeItemName(alias)
		for _, item := range dataset.Items {
			if normalizeItemName(item.Name) == target {
				return item, nil
			}
		}
	}
	candidates := make([]string, 0, 4)
	seen := map[string]bool{}
	addCandidate := func(candidate string) {
		if candidate == "" || seen[candidate] {
			return
		}
		seen[candidate] = true
		candidates = append(candidates, candidate)
	}
	for _, item := range dataset.Items {
		if item.Type < 0 {
			continue
		}
		normalized := normalizeItemName(item.Name)
		if normalized == "" {
			continue
		}
		if strings.Contains(normalized, query) || (len([]rune(query)) >= 2 && strings.Contains(query, normalized)) {
			addCandidate(item.Name)
		}
	}
	for alias, target := range blueprintItemAliases {
		if strings.Contains(alias, query) {
			addCandidate(target)
		}
	}
	if len(candidates) > 1 {
		sort.Strings(candidates)
	}
	if len(candidates) == 1 {
		for _, item := range dataset.Items {
			if item.Name == candidates[0] {
				return item, nil
			}
		}
	}
	if len(candidates) > 1 {
		shown := candidates
		if len(shown) > 12 {
			shown = shown[:12]
		}
		return quant.Item{}, fmt.Errorf("物品名称“%s”存在歧义，可能是指：%s；请使用完整名称或 itemId", strings.TrimSpace(name), strings.Join(shown, "、"))
	}
	return quant.Item{}, fmt.Errorf("未找到物品“%s”，请使用完整物品名称、itemId 或先调用 describe_dataset 查询", strings.TrimSpace(name))
}

// normalizeItemName 归一化物品名称用于匹配。
// 使用：物品解析；边界：去除全部空白并转小写，不修改其他字符。
func normalizeItemName(value string) string {
	var builder strings.Builder
	for _, char := range strings.ToLower(strings.TrimSpace(value)) {
		if unicode.IsSpace(char) {
			continue
		}
		builder.WriteRune(char)
	}
	return builder.String()
}

// itemName 返回物品名称。
// 使用：摘要与自动命名；边界：缺失时回退为物品 ID 文本，不返回空字符串。
func itemName(dataset *quant.Dataset, itemID int) string {
	if dataset != nil {
		if item, ok := dataset.ByID[itemID]; ok && strings.TrimSpace(item.Name) != "" {
			return item.Name
		}
	}
	return fmt.Sprintf("物品 %d", itemID)
}

// autoBlueprintName 按工作台默认规则生成蓝图标题。
// 使用：solve_production 提示与 start_blueprint_generation 默认命名；边界：目标名称与产量用 + 连接并追加“每分钟”，去除 Windows 非法字符。
func autoBlueprintName(dataset *quant.Dataset, plan quant.Result) string {
	parts := make([]string, 0, len(plan.Targets))
	for _, target := range plan.Targets {
		if target.ItemID == 0 {
			continue
		}
		parts = append(parts, itemName(dataset, target.ItemID)+" "+formatPlanRate(target))
	}
	if len(parts) == 0 {
		return "量化产线"
	}
	return sanitizeBlueprintName(strings.Join(parts, " + ") + " 每分钟")
}

// formatPlanRate 格式化目标每分钟产量。
// 使用：自动蓝图命名；边界：优先使用精确十进制投影，最多保留两位小数并去除尾随零。
func formatPlanRate(target quant.Target) string {
	value := target.RatePerMinute
	if target.Exact != nil {
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(target.Exact.Decimal), 64); err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) && parsed > 0 {
			value = parsed
		}
	}
	if value <= 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return "0"
	}
	rounded := math.Round(value*100) / 100
	if rounded == 0 {
		return strconv.FormatFloat(value, 'g', -1, 64)
	}
	text := strconv.FormatFloat(rounded, 'f', 2, 64)
	text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
	return text
}

// sanitizeBlueprintName 清理蓝图名称中的非法文件名字符并限制长度。
// 使用：自动命名与用户指定名称；边界：最多 60 字，去除末尾空格与点号，空值回退“量化产线”。
func sanitizeBlueprintName(value string) string {
	replacer := strings.NewReplacer("<", "", ">", "", ":", "", "\"", "", "/", "", "\\", "", "|", "", "?", "", "*", "")
	text := replacer.Replace(strings.TrimSpace(value))
	runes := []rune(text)
	if len(runes) > 60 {
		runes = runes[:60]
	}
	text = strings.TrimRight(string(runes), " .\t\r\n")
	if text == "" {
		return "量化产线"
	}
	return text
}
