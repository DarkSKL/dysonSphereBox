package agent

// 文件职责：实现地图种子 MCP 工具 Handler：启动异步搜索/星系查询任务、查询任务、取消任务与前端任务列表接口。
// 使用：search_seed 相关工具通过本文件校验收参、创建 seedTask，并调用 system.SeedService 桥接前端 WASM Worker。
// 边界：不直接加载 WASM、不访问文件/数据库；任务仅保存在内存；所有最终结果按筛选条件和 limits 裁剪并保留条件截断标记。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	agentConstant "DysonSphereBox/constant/agent"
	agentMCP "DysonSphereBox/helper/agent/mcp"
	agentToolkit "DysonSphereBox/helper/agent/toolkit"
)

const (
	defaultSeedMaxHits = 32
	maxSeedMaxHits     = 1024
	// defaultSeedStopAfterHits 是 MCP 区间搜索默认停搜阈值，省略参数时使用。
	defaultSeedStopAfterHits  = 32
	maxSeedStarsPerSeed       = 5
	maxSeedRangeLength        = 100_000_000
	maxSeedRuleBytes          = 16 * 1024
	maxSeedStarNumbers        = 8
	maxSeedPlanetNumbers      = 8
	maxSeedThemeIDs           = 10
	defaultSeedMaxStars       = 2
	maxSeedMaxStars           = 5
	defaultSeedMaxPlanets     = 2
	maxSeedMaxPlanets         = 5
	defaultSeedMaxVeins       = 4
	maxSeedMaxVeins           = 6
	defaultSeedMaxResources   = 6
	maxSeedMaxResources       = 8
	seedBridgeOperationSearch = "seedSearch"
	seedBridgeOperationQuery  = "seedQuery"
	defaultSeedSearchStart    = "0"
	defaultSeedSearchEnd      = "99999999"
	defaultSeedSearchMode     = "star"
	defaultSeedQuerySeed      = "00000001"
	defaultSeedConcurrency    = 16
	maxSeedConcurrency        = 32
)

type seedParamsArg struct {
	StarCount           int     `json:"starCount"`
	ResourceMultiplier  float64 `json:"resourceMultiplier"`
	HiveInitialColonize float64 `json:"hiveInitialColonize"`
	HiveMaxDensity      float64 `json:"hiveMaxDensity"`
}

type seedParamsPayload struct {
	StarCount           int     `json:"starCount"`
	ResourceMultiplier  float64 `json:"resourceMultiplier"`
	HiveInitialColonize float64 `json:"hiveInitialColonize"`
	HiveMaxDensity      float64 `json:"hiveMaxDensity"`
}

type startSeedSearchTaskArgs struct {
	Mode      string          `json:"mode"`
	StartSeed string          `json:"startSeed"`
	EndSeed   string          `json:"endSeed"`
	Params    seedParamsArg   `json:"params"`
	Rule      json.RawMessage `json:"rule"`
	MaxHits   int             `json:"maxHits"`
	// StopAfterHits 控制提前停搜；省略使用默认值，-1 扫完整个区间。
	StopAfterHits       *int  `json:"stopAfterHits"`
	MaxStarsPerSeed     int   `json:"maxStarsPerSeed"`
	IncludeMatchedStars *bool `json:"includeMatchedStars"`
	BatchSize           int   `json:"batchSize"`
	Concurrency         int   `json:"concurrency"`
}

type seedStarSelectorArg struct {
	StarNumbers []int           `json:"starNumbers"`
	Rule        json.RawMessage `json:"rule"`
}

type seedPlanetFilterArg struct {
	All           bool     `json:"all"`
	PlanetNumbers []int    `json:"planetNumbers"`
	Types         []string `json:"types"`
	ThemeIDs      []int    `json:"themeIds"`
	OceanTypes    []int    `json:"oceanTypes"`
	GasTypes      []int    `json:"gasTypes"`
	VeinTypes     []string `json:"veinTypes"`
}

type seedLimitsArg struct {
	MaxStars          int `json:"maxStars"`
	MaxPlanetsPerStar int `json:"maxPlanetsPerStar"`
	MaxVeinsPerPlanet int `json:"maxVeinsPerPlanet"`
	MaxResourceItems  int `json:"maxResourceItems"`
}

type startSeedGalaxyQueryTaskArgs struct {
	Seed         string               `json:"seed"`
	Params       seedParamsArg        `json:"params"`
	StarSelector seedStarSelectorArg  `json:"starSelector"`
	Include      []string             `json:"include"`
	PlanetFilter *seedPlanetFilterArg `json:"planetFilter"`
	Limits       seedLimitsArg        `json:"limits"`
}

type seedSearchTaskPayload struct {
	Kind      string            `json:"kind"`
	Mode      string            `json:"mode"`
	StartSeed int               `json:"startSeed"`
	EndSeed   int               `json:"endSeed"`
	StartCode string            `json:"startCode"`
	EndCode   string            `json:"endCode"`
	Params    seedParamsPayload `json:"params"`
	Rule      json.RawMessage   `json:"rule"`
	MaxHits   int               `json:"maxHits"`
	// StopAfterHits 向前端传递已校验的停搜阈值，与返回条数独立。
	StopAfterHits       int  `json:"stopAfterHits"`
	MaxStarsPerSeed     int  `json:"maxStarsPerSeed"`
	IncludeMatchedStars bool `json:"includeMatchedStars"`
	BatchSize           int  `json:"batchSize"`
	Concurrency         int  `json:"concurrency"`
}

type seedQueryTaskPayload struct {
	Kind         string               `json:"kind"`
	Seed         int                  `json:"seed"`
	SeedCode     string               `json:"seedCode"`
	Params       seedParamsPayload    `json:"params"`
	StarSelector seedStarSelectorArg  `json:"starSelector"`
	Include      []string             `json:"include"`
	PlanetFilter *seedPlanetFilterArg `json:"planetFilter"`
	Limits       seedLimitsArg        `json:"limits"`
}

// toolStartSeedSearchTask 启动异步区间搜索任务并立即返回任务句柄。
// 使用：start_seed_search_task；边界：校验失败不创建任务；任务完成/失败/取消通过自动任务通知与 get_seed_task 返回。
func (s *AgentService) toolStartSeedSearchTask(ctx context.Context, args json.RawMessage) (any, error) {
	var input startSeedSearchTaskArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	mode := strings.TrimSpace(input.Mode)
	if mode == "" {
		mode = defaultSeedSearchMode
	}
	if mode != "star" && mode != "galaxy" {
		return nil, errors.New("mode 只能为 star 或 galaxy")
	}
	if strings.TrimSpace(input.StartSeed) == "" {
		input.StartSeed = defaultSeedSearchStart
	}
	if strings.TrimSpace(input.EndSeed) == "" {
		input.EndSeed = defaultSeedSearchEnd
	}
	start, startCode, err := parseSeedCode(input.StartSeed, "startSeed")
	if err != nil {
		return nil, err
	}
	end, endCode, err := parseSeedCode(input.EndSeed, "endSeed")
	if err != nil {
		return nil, err
	}
	if start > end {
		return nil, errors.New("startSeed 不能大于 endSeed")
	}
	if end-start+1 > maxSeedRangeLength {
		return nil, fmt.Errorf("种子区间长度不能超过 %d", maxSeedRangeLength)
	}
	params, err := normalizeSeedParams(input.Params)
	if err != nil {
		return nil, err
	}
	rawRule := bytes.TrimSpace(input.Rule)
	if len(rawRule) == 0 || bytes.Equal(rawRule, []byte("null")) {
		rawRule = json.RawMessage(`{"type":"Birth"}`)
	}
	rule, err := validateSeedRuleRaw(rawRule, "rule")
	if err != nil {
		return nil, err
	}
	maxHits := input.MaxHits
	if maxHits == 0 {
		maxHits = defaultSeedMaxHits
	}
	if maxHits < 1 || maxHits > maxSeedMaxHits {
		return nil, fmt.Errorf("maxHits 必须在 1 到 %d 之间", maxSeedMaxHits)
	}
	stopAfterHits := defaultSeedStopAfterHits
	if input.StopAfterHits != nil {
		stopAfterHits = *input.StopAfterHits
	}
	if stopAfterHits != -1 && stopAfterHits < 1 {
		return nil, errors.New("stopAfterHits 必须为正整数或 -1（搜索完整区间）")
	}
	maxStarsPerSeed := input.MaxStarsPerSeed
	if maxStarsPerSeed == 0 {
		maxStarsPerSeed = 1
	}
	if maxStarsPerSeed < 1 || maxStarsPerSeed > maxSeedStarsPerSeed {
		return nil, fmt.Errorf("maxStarsPerSeed 必须在 1 到 %d 之间", maxSeedStarsPerSeed)
	}
	includeMatchedStars := true
	if input.IncludeMatchedStars != nil {
		includeMatchedStars = *input.IncludeMatchedStars
	}
	batchSize := input.BatchSize
	if batchSize == 0 {
		batchSize = 32
	}
	switch batchSize {
	case 16, 32, 64, 128, 256:
	default:
		return nil, errors.New("batchSize 只能为 16、32、64、128 或 256")
	}
	concurrency := input.Concurrency
	if concurrency == 0 {
		concurrency = defaultSeedConcurrency
	}
	if concurrency < 1 || concurrency > maxSeedConcurrency {
		return nil, fmt.Errorf("concurrency 必须在 1 到 %d 之间", maxSeedConcurrency)
	}
	if s.Deps.Seed == nil {
		return nil, errors.New("种子计算服务不可用")
	}
	payload := seedSearchTaskPayload{
		Kind:                agentConstant.SeedTaskKindSearch,
		Mode:                mode,
		StartSeed:           start,
		EndSeed:             end,
		StartCode:           startCode,
		EndCode:             endCode,
		Params:              params,
		Rule:                rule,
		MaxHits:             maxHits,
		StopAfterHits:       stopAfterHits,
		MaxStarsPerSeed:     maxStarsPerSeed,
		IncludeMatchedStars: includeMatchedStars,
		BatchSize:           batchSize,
		Concurrency:         concurrency,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, errors.New("种子搜索参数序列化失败")
	}
	total := end - start + 1
	progress := seedTaskProgress{
		Stage:     "queued",
		StartSeed: startCode,
		EndSeed:   endCode,
		NextSeed:  startCode,
		Queried:   0,
		Total:     total,
	}
	return s.startSeedTask(ctx, agentConstant.SeedTaskKindSearch, "已创建种子搜索任务", progress, encoded), nil
}

// toolStartSeedGalaxyQueryTask 启动异步单种子星系查询任务并立即返回任务句柄。
// 使用：start_seed_galaxy_query_task；边界：必须提供恒星选择器与详细包含范围；行星级内容要求 planetFilter。
func (s *AgentService) toolStartSeedGalaxyQueryTask(ctx context.Context, args json.RawMessage) (any, error) {
	var input startSeedGalaxyQueryTaskArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.Seed) == "" {
		input.Seed = defaultSeedQuerySeed
	}
	selectorRuleEmpty := len(bytes.TrimSpace(input.StarSelector.Rule)) == 0 || bytes.Equal(bytes.TrimSpace(input.StarSelector.Rule), []byte("null"))
	if len(input.StarSelector.StarNumbers) == 0 && selectorRuleEmpty {
		input.StarSelector.StarNumbers = []int{1}
	}
	if len(input.Include) == 0 {
		input.Include = []string{"galaxyResources", "stars", "planets", "veins", "gases"}
	}
	if input.PlanetFilter == nil {
		for _, value := range input.Include {
			if value == "planets" || value == "veins" || value == "gases" {
				input.PlanetFilter = &seedPlanetFilterArg{All: true}
				break
			}
		}
	}
	seed, seedCode, err := parseSeedCode(input.Seed, "seed")
	if err != nil {
		return nil, err
	}
	params, err := normalizeSeedParams(input.Params)
	if err != nil {
		return nil, err
	}
	starNumbers, err := normalizeStarSelector(input.StarSelector, params.StarCount)
	if err != nil {
		return nil, err
	}
	if starNumbers == nil {
		starNumbers = []int{}
	}
	include, err := normalizeSeedInclude(input.Include)
	if err != nil {
		return nil, err
	}
	planetFilter, err := normalizeSeedPlanetFilter(input.PlanetFilter, include)
	if err != nil {
		return nil, err
	}
	limits, err := normalizeSeedLimits(input.Limits)
	if err != nil {
		return nil, err
	}
	if s.Deps.Seed == nil {
		return nil, errors.New("种子计算服务不可用")
	}
	payload := seedQueryTaskPayload{
		Kind:     agentConstant.SeedTaskKindQuery,
		Seed:     seed,
		SeedCode: seedCode,
		Params:   params,
		StarSelector: seedStarSelectorArg{
			StarNumbers: starNumbers,
			Rule:        input.StarSelector.Rule,
		},
		Include:      include,
		PlanetFilter: planetFilter,
		Limits:       limits,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, errors.New("星系查询参数序列化失败")
	}
	progress := seedTaskProgress{Stage: "queued"}
	return s.startSeedTask(ctx, agentConstant.SeedTaskKindQuery, "已创建星系查询任务", progress, encoded), nil
}

func (s *AgentService) startSeedTask(ctx context.Context, kind, message string, progress seedTaskProgress, payload json.RawMessage) agentMCP.TaskResult {
	taskContext, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	taskID := s.nextID("seed")
	ownerSessionID := agentMCP.AgentSessionIDFromContext(ctx)
	ownerMCPID := agentMCP.TaskOwnerIDFromContext(ctx)
	s.seedTasks.add(&seedTask{
		ID:             taskID,
		Kind:           kind,
		Status:         agentConstant.TaskQueued,
		Message:        message,
		Progress:       seedTaskProgressOrZero(progress),
		OwnerSessionID: ownerSessionID,
		OwnerMCPID:     ownerMCPID,
		cancel:         cancel,
		done:           done,
	})
	s.registerTaskNotice(taskID, ownerSessionID, agentMCP.AgentGroupIDFromContext(ctx), ownerMCPID, agentMCP.AgentToolNameFromContext(ctx))
	s.emitSeedTaskUpdated(taskID)
	current, exists := s.seedTasks.get(taskID)
	if !exists {
		current = seedTask{ID: taskID, Kind: kind, Status: agentConstant.TaskQueued, Message: message, Progress: progress, OwnerSessionID: ownerSessionID, OwnerMCPID: ownerMCPID}
	}
	go func() {
		defer close(done)
		s.runSeedTask(taskContext, cancel, taskID, kind, payload)
	}()
	return agentMCP.TaskResult{Task: current.toTaskDetailed(), Fallback: current.taskView()}
}

func (s *AgentService) runSeedTask(ctx context.Context, cancel context.CancelFunc, taskID, kind string, payload json.RawMessage) {
	defer cancel()
	defer func() {
		if recovered := recover(); recovered != nil {
			if s.seedTasks.fail(taskID, fmt.Sprintf("种子任务异常：%v", recovered), true) {
				s.emitSeedTaskUpdated(taskID)
			}
		}
	}()
	if _, ok := s.seedTasks.get(taskID); !ok {
		return
	}
	if ctx.Err() != nil && kind != agentConstant.SeedTaskKindSearch {
		return
	}
	runningMessage := "正在搜索种子区间"
	if kind == agentConstant.SeedTaskKindQuery {
		runningMessage = "正在生成星系"
	}
	if !s.seedTasks.update(taskID, func(task *seedTask) {
		task.Status = agentConstant.TaskRunning
		if !task.Canceled {
			task.Message = runningMessage
		}
		if task.Kind == agentConstant.SeedTaskKindQuery {
			task.Progress.Stage = "generating"
		}
	}) {
		return
	}
	s.emitSeedTaskUpdated(taskID)
	progressCallback := func(raw json.RawMessage) {
		s.applySeedTaskProgress(taskID, raw)
	}
	result, err := s.Deps.Seed.Execute(ctx, kind, payload, progressCallback)
	if err != nil {
		if s.seedTasks.fail(taskID, err.Error(), false) {
			s.emitSeedTaskUpdated(taskID)
		}
		return
	}
	trimmed := bytes.TrimSpace(result)
	if len(trimmed) == 0 || !json.Valid(trimmed) {
		if s.seedTasks.fail(taskID, "种子计算结果不是合法 JSON", false) {
			s.emitSeedTaskUpdated(taskID)
		}
		return
	}
	var summaryPayload struct {
		Summary  string            `json:"summary"`
		Progress *seedTaskProgress `json:"progress"`
	}
	_ = json.Unmarshal(trimmed, &summaryPayload)
	message := "种子搜索完成"
	if kind == agentConstant.SeedTaskKindQuery {
		message = "星系查询完成"
	}
	if !s.seedTasks.complete(taskID, trimmed, summaryPayload.Summary, message, summaryPayload.Progress) {
		return
	}
	s.emitSeedTaskUpdated(taskID)
}

func (s *AgentService) applySeedTaskProgress(taskID string, raw json.RawMessage) {
	var progress seedTaskProgress
	if err := json.Unmarshal(raw, &progress); err != nil {
		return
	}
	progress = seedTaskProgressOrZero(progress)
	message := "正在搜索种子区间"
	switch progress.Stage {
	case "generating":
		message = "正在生成星系"
	case "filtering":
		message = "正在筛选星系内容"
	case "completed":
		message = "处理完成"
	}
	changed := s.seedTasks.update(taskID, func(task *seedTask) {
		if task.Kind == agentConstant.SeedTaskKindSearch {
			if progress.Stage == "" {
				progress.Stage = task.Progress.Stage
			}
			if progress.StartSeed == "" {
				progress.StartSeed = task.Progress.StartSeed
			}
			if progress.EndSeed == "" {
				progress.EndSeed = task.Progress.EndSeed
			}
			if progress.Total == 0 {
				progress.Total = task.Progress.Total
			}
		}
		task.Progress = progress
		if !task.Canceled {
			task.Message = message
		}
	})
	if changed {
		s.emitSeedTaskUpdated(taskID)
	}
}

// toolGetSeedTask 查询异步种子任务摘要与终态结果。
// 使用：get_seed_task；边界：非归属任务返回不存在；不返回原始星图。
func (s *AgentService) toolGetSeedTask(ctx context.Context, args json.RawMessage) (any, error) {
	var input taskIDArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	taskID := strings.TrimSpace(input.TaskID)
	if taskID == "" {
		return nil, errors.New("taskId 不能为空")
	}
	task, ok := s.seedTasks.get(taskID)
	s.processRetiredSeedTasks()
	if !ok || !seedTaskVisibleToContext(ctx, task) {
		return nil, errors.New("种子任务不存在或已过期")
	}
	return task.taskView(), nil
}

// toolCancelSeedTask 取消异步种子任务并通知前端终止当前 Worker。
// 使用：cancel_seed_task；边界：区间搜索等待部分结果回传，不自动重启。
func (s *AgentService) toolCancelSeedTask(ctx context.Context, args json.RawMessage) (any, error) {
	var input taskIDArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	taskID := strings.TrimSpace(input.TaskID)
	if taskID == "" {
		return nil, errors.New("taskId 不能为空")
	}
	task, ok := s.seedTasks.get(taskID)
	if !ok || !seedTaskVisibleToContext(ctx, task) {
		return nil, errors.New("种子任务不存在或已过期")
	}
	if _, changed := s.seedTasks.cancel(taskID); changed {
		s.emitSeedTaskUpdated(taskID)
	}
	if task.Kind == agentConstant.SeedTaskKindSearch && !task.terminal() && task.done != nil {
		select {
		case <-task.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	updated, ok := s.seedTasks.get(taskID)
	if !ok {
		return nil, errors.New("种子任务不存在或已过期")
	}
	return updated.taskView(), nil
}

// GetSeedTask 返回前端任务卡片使用的种子任务摘要。
// 使用：聊天页任务事件刷新；边界：不返回完整结果 JSON，只返回摘要与进度。
func (s *AgentService) GetSeedTask(taskID string) (SeedTaskDTO, error) {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return SeedTaskDTO{}, errors.New("任务 ID 不能为空")
	}
	task, ok := s.seedTasks.get(taskID)
	s.processRetiredSeedTasks()
	if !ok || delegatedSessionID(task.OwnerSessionID) {
		return SeedTaskDTO{}, errors.New("种子任务不存在或已过期")
	}
	dto := task.taskDTO()
	if task.Status == agentConstant.TaskFailed || task.ProtocolFailed {
		dto.Error = task.Message
	}
	return dto, nil
}

// ListSeedTasks 返回当前内存中的种子任务摘要列表。
// 使用：聊天页挂载/激活恢复任务卡片；边界：最多保留当前容量上限的任务。
func (s *AgentService) ListSeedTasks() []SeedTaskDTO {
	tasks := s.seedTasks.list()
	s.processRetiredSeedTasks()
	result := make([]SeedTaskDTO, 0, len(tasks))
	for _, task := range tasks {
		if delegatedSessionID(task.OwnerSessionID) {
			continue
		}
		dto := task.taskDTO()
		if task.Status == agentConstant.TaskFailed || task.ProtocolFailed {
			dto.Error = task.Message
		}
		result = append(result, dto)
	}
	return result
}

func seedTaskVisibleToContext(ctx context.Context, task seedTask) bool {
	sessionID := agentMCP.AgentSessionIDFromContext(ctx)
	if sessionID == "" || task.OwnerSessionID == "" {
		return true
	}
	return sessionID == task.OwnerSessionID
}

func parseSeedCode(raw, field string) (int, string, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return 0, "", fmt.Errorf("%s 不能为空", field)
	}
	if len(text) > 8 {
		return 0, "", fmt.Errorf("%s 必须为 1 到 8 位十进制数字", field)
	}
	for _, char := range text {
		if char < '0' || char > '9' {
			return 0, "", fmt.Errorf("%s 必须为 1 到 8 位十进制数字", field)
		}
	}
	value, err := strconv.Atoi(text)
	if err != nil || value < 0 || value > 99_999_999 {
		return 0, "", fmt.Errorf("%s 必须在 0 到 99999999 之间", field)
	}
	return value, fmt.Sprintf("%08d", value), nil
}

func normalizeSeedParams(input seedParamsArg) (seedParamsPayload, error) {
	starCount := input.StarCount
	if starCount == 0 {
		starCount = 64
	}
	if starCount < 32 || starCount > 64 {
		return seedParamsPayload{}, errors.New("starCount 必须在 32 到 64 之间")
	}
	multiplier := input.ResourceMultiplier
	if multiplier == 0 {
		multiplier = 1
	}
	if !containsSeedFloat([]float64{0.1, 0.5, 0.8, 1, 1.5, 2, 3, 5, 8, 100}, multiplier) {
		return seedParamsPayload{}, errors.New("resourceMultiplier 不在支持范围内")
	}
	initial := input.HiveInitialColonize
	if initial == 0 {
		initial = 1
	}
	if !containsSeedFloat([]float64{0.01, 0.25, 0.5, 0.75, 1, 1.5, 2}, initial) {
		return seedParamsPayload{}, errors.New("hiveInitialColonize 不在支持范围内")
	}
	density := input.HiveMaxDensity
	if density == 0 {
		density = 1
	}
	if !containsSeedFloat([]float64{1, 1.5, 2, 2.5, 3}, density) {
		return seedParamsPayload{}, errors.New("hiveMaxDensity 不在支持范围内")
	}
	return seedParamsPayload{
		StarCount:           starCount,
		ResourceMultiplier:  multiplier,
		HiveInitialColonize: initial,
		HiveMaxDensity:      density,
	}, nil
}

func containsSeedFloat(options []float64, value float64) bool {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return false
	}
	for _, option := range options {
		if math.Abs(option-value) < 1e-9 {
			return true
		}
	}
	return false
}

var (
	seedRuleStarTypes  = map[string]bool{"MainSeqStar": true, "GiantStar": true, "WhiteDwarf": true, "NeutronStar": true, "BlackHole": true}
	seedRuleSpectrs    = map[string]bool{"M": true, "K": true, "G": true, "F": true, "A": true, "B": true, "O": true, "X": true}
	seedRuleVeinTypes  = map[string]bool{"Iron": true, "Copper": true, "Silicium": true, "Titanium": true, "Stone": true, "Coal": true, "Oil": true, "Fireice": true, "Diamond": true, "Fractal": true, "Crysrub": true, "Grat": true, "Bamboo": true, "Mag": true}
	seedRuleOceanTypes = map[int]bool{0: true, -2: true, -1: true, 1000: true, 1116: true}
	seedRuleGasTypes   = map[int]bool{1011: true, 1120: true, 1121: true}
	seedRuleLeafTypes  = map[string]bool{
		"And": true, "Or": true, "StarType": true, "Spectr": true, "Luminosity": true, "DysonRadius": true,
		"AverageVeinAmount": true, "VeinAmount": true, "PlanetCount": true, "SatelliteCount": true, "TidalLockCount": true,
		"PlanetInDysonCount": true, "GasCount": true, "GasRate": true, "OceanType": true, "ThemeId": true,
		"Birth": true, "BirthDistance": true, "XDistance": true, "HiveCount": true,
	}
	seedRuleCompositeTypes = map[string]bool{
		"Composite": true, "CompositeAnd": true, "CompositeOr": true,
	}
	seedRuleDistanceTypes = map[string]bool{"SpectrDistance": true}
)

func validateSeedRuleRaw(raw json.RawMessage, field string) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, fmt.Errorf("%s 不能为空", field)
	}
	if len(trimmed) > maxSeedRuleBytes {
		return nil, fmt.Errorf("%s 超过大小上限", field)
	}
	if !json.Valid(trimmed) {
		return nil, fmt.Errorf("%s 不是合法 JSON", field)
	}
	var value any
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return nil, fmt.Errorf("%s 必须为 JSON 对象", field)
	}
	object, ok := value.(map[string]any)
	if !ok || len(object) == 0 {
		return nil, fmt.Errorf("%s 不能为空规则对象", field)
	}
	leaves := 0
	maxLeaves := 16
	maxDepth := 3
	// 统计规则支持外层与、内层或、单条计数，再容纳条件集的三层组合。
	if seedRuleContainsComposite(object) {
		maxLeaves = 256
		maxDepth = 6
	}
	if err := validateSeedRuleNode(object, field, 1, &leaves, maxLeaves, maxDepth); err != nil {
		return nil, err
	}
	if leaves == 0 {
		return nil, fmt.Errorf("%s 至少需要一条叶子规则", field)
	}
	copied := make(json.RawMessage, len(trimmed))
	copy(copied, trimmed)
	return copied, nil
}

func checkSeedRuleKeys(object map[string]any, path string, allowed ...string) error {
	allowedSet := make(map[string]bool, len(allowed))
	for _, key := range allowed {
		allowedSet[key] = true
	}
	for key := range object {
		if !allowedSet[key] {
			return fmt.Errorf("%s 含不支持的字段 %s", path, key)
		}
	}
	return nil
}

func requireSeedRuleString(object map[string]any, key, path string, allowed map[string]bool) (string, error) {
	raw, exists := object[key]
	if !exists {
		return "", fmt.Errorf("%s 缺少 %s", path, key)
	}
	text, ok := raw.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("%s.%s 必须为非空字符串", path, key)
	}
	if allowed != nil && !allowed[text] {
		return "", fmt.Errorf("%s.%s 不在支持范围内", path, key)
	}
	return text, nil
}

func requireSeedRuleBool(object map[string]any, key, path string) error {
	raw, exists := object[key]
	if !exists {
		return fmt.Errorf("%s 缺少 %s", path, key)
	}
	if _, ok := raw.(bool); !ok {
		return fmt.Errorf("%s.%s 必须为布尔值", path, key)
	}
	return nil
}

func optionalSeedRuleBool(object map[string]any, key, path string) error {
	raw, exists := object[key]
	if !exists {
		return nil
	}
	if _, ok := raw.(bool); !ok {
		return fmt.Errorf("%s.%s 必须为布尔值", path, key)
	}
	return nil
}

func requireSeedRuleInteger(object map[string]any, key, path string, allowed map[int]bool) (int, error) {
	raw, exists := object[key]
	if !exists {
		return 0, fmt.Errorf("%s 缺少 %s", path, key)
	}
	number, ok := raw.(float64)
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) || math.Trunc(number) != number {
		return 0, fmt.Errorf("%s.%s 必须为整数", path, key)
	}
	value := int(number)
	if allowed != nil && !allowed[value] {
		return 0, fmt.Errorf("%s.%s 不在支持范围内", path, key)
	}
	return value, nil
}

func requireSeedRuleStringArray(object map[string]any, key, path string, allowed map[string]bool, maxItems int) error {
	raw, exists := object[key]
	if !exists {
		return fmt.Errorf("%s 缺少 %s", path, key)
	}
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return fmt.Errorf("%s.%s 必须为非空数组", path, key)
	}
	if len(items) > maxItems {
		return fmt.Errorf("%s.%s 最多包含 %d 项", path, key, maxItems)
	}
	seen := make(map[string]bool, len(items))
	for index, item := range items {
		text, ok := item.(string)
		if !ok || (allowed != nil && !allowed[text]) {
			return fmt.Errorf("%s.%s[%d] 不在支持范围内", path, key, index)
		}
		if seen[text] {
			return fmt.Errorf("%s.%s[%d] 重复", path, key, index)
		}
		seen[text] = true
	}
	return nil
}

func validateSeedRuleCondition(value any, path string) error {
	return validateSeedRuleConditionAt(value, path+".condition")
}

func validateSeedRuleCompositeCondition(value any, fullPath string) error {
	if err := validateSeedRuleConditionAt(value, fullPath); err != nil {
		return err
	}
	condition := value.(map[string]any)
	kind := condition["type"].(string)
	if kind != "Eq" && kind != "Gte" && kind != "Lte" {
		return fmt.Errorf("%s.type 只支持 Eq、Gte 或 Lte", fullPath)
	}
	number, ok := condition["value"].(float64)
	if !ok || math.Trunc(number) != number || number < 0 {
		return fmt.Errorf("%s.value 必须为非负整数", fullPath)
	}
	return nil
}

func validateSeedRuleConditionAt(value any, fullPath string) error {
	condition, ok := value.(map[string]any)
	if !ok || len(condition) == 0 {
		return fmt.Errorf("%s 不能为空", fullPath)
	}
	if err := checkSeedRuleKeys(condition, fullPath, "type", "value"); err != nil {
		return err
	}
	kind, ok := condition["type"].(string)
	if !ok {
		return fmt.Errorf("%s.type 必须为比较符", fullPath)
	}
	switch kind {
	case "Eq", "Neq", "Lt", "Lte", "Gt", "Gte", "Between", "NotBetween":
	default:
		return fmt.Errorf("%s.type 不在支持范围内", fullPath)
	}
	rawValue, exists := condition["value"]
	if !exists {
		return fmt.Errorf("%s 缺少 value", fullPath)
	}
	if kind == "Between" || kind == "NotBetween" {
		pair, ok := rawValue.([]any)
		if !ok || len(pair) != 2 {
			return fmt.Errorf("%s.value 必须为两个数字的数组", fullPath)
		}
		minValue, minOK := pair[0].(float64)
		maxValue, maxOK := pair[1].(float64)
		if !minOK || !maxOK || math.IsNaN(minValue) || math.IsInf(minValue, 0) || math.IsNaN(maxValue) || math.IsInf(maxValue, 0) {
			return fmt.Errorf("%s.value 必须为有限数字", fullPath)
		}
		if minValue > maxValue {
			return fmt.Errorf("%s.value 最小值不能大于最大值", fullPath)
		}
		return nil
	}
	number, ok := rawValue.(float64)
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) {
		return fmt.Errorf("%s.value 必须为有限数字", fullPath)
	}
	return nil
}

// 职责：约束周围恒星与黑雾规则的比较值；使用：在规则分派时检查；边界：标量与区间两端均不得为负，数量须为整数。
func validateSeedRuleThreshold(value any, path string, integer bool) error {
	if err := validateSeedRuleConditionAt(value, path); err != nil {
		return err
	}
	raw := value.(map[string]any)["value"]
	values, isRange := raw.([]any)
	if !isRange {
		values = []any{raw}
	}
	for _, item := range values {
		number := item.(float64)
		if number < 0 || (integer && math.Trunc(number) != number) {
			return fmt.Errorf("%s.value 必须符合非负距离或整数数量的要求", path)
		}
	}
	return nil
}

func seedRuleContainsComposite(value any) bool {
	switch typed := value.(type) {
	case map[string]any:
		if kind, ok := typed["type"].(string); ok && strings.HasPrefix(kind, "Composite") {
			return true
		}
		for _, child := range typed {
			if seedRuleContainsComposite(child) {
				return true
			}
		}
	case []any:
		for _, child := range typed {
			if seedRuleContainsComposite(child) {
				return true
			}
		}
	}
	return false
}

func validateSeedRuleNode(object map[string]any, path string, depth int, leaves *int, maxLeaves, maxDepth int) error {
	if depth > maxDepth {
		return fmt.Errorf("%s 规则嵌套层数过多", path)
	}
	if len(object) == 0 {
		return fmt.Errorf("%s 不能为空规则对象", path)
	}
	rawType, exists := object["type"]
	if !exists {
		return fmt.Errorf("%s 缺少 type", path)
	}
	ruleType, ok := rawType.(string)
	if !ok || strings.TrimSpace(ruleType) == "" {
		return fmt.Errorf("%s.type 必须为非空字符串", path)
	}
	if !seedRuleLeafTypes[ruleType] && !seedRuleCompositeTypes[ruleType] && !seedRuleDistanceTypes[ruleType] {
		return fmt.Errorf("%s.type 不在支持范围内：%s", path, ruleType)
	}
	leaf := func() error {
		*leaves += 1
		if *leaves > maxLeaves {
			return fmt.Errorf("%s 规则叶节点超过 %d 条", path, maxLeaves)
		}
		return nil
	}
	switch ruleType {
	case "And", "Or":
		if err := checkSeedRuleKeys(object, path, "type", "rules"); err != nil {
			return err
		}
		rawRules, exists := object["rules"]
		if !exists {
			return fmt.Errorf("%s 缺少 rules", path)
		}
		rules, ok := rawRules.([]any)
		if !ok || len(rules) == 0 {
			return fmt.Errorf("%s.rules 必须为非空数组", path)
		}
		if len(rules) > 16 {
			return fmt.Errorf("%s.rules 最多包含 16 项", path)
		}
		for index, child := range rules {
			childObject, ok := child.(map[string]any)
			if !ok || len(childObject) == 0 {
				return fmt.Errorf("%s.rules[%d] 不能为空规则对象", path, index)
			}
			if err := validateSeedRuleNode(childObject, fmt.Sprintf("%s.rules[%d]", path, index), depth+1, leaves, maxLeaves, maxDepth); err != nil {
				return err
			}
		}
	case "CompositeAnd", "CompositeOr":
		if err := checkSeedRuleKeys(object, path, "type", "rules"); err != nil {
			return err
		}
		rawRules, exists := object["rules"]
		if !exists {
			return fmt.Errorf("%s 缺少 rules", path)
		}
		rules, ok := rawRules.([]any)
		if !ok || len(rules) == 0 {
			return fmt.Errorf("%s.rules 必须为非空数组", path)
		}
		if len(rules) > 16 {
			return fmt.Errorf("%s.rules 最多包含 16 项", path)
		}
		for index, child := range rules {
			childObject, ok := child.(map[string]any)
			if !ok || len(childObject) == 0 {
				return fmt.Errorf("%s.rules[%d] 不能为空规则对象", path, index)
			}
			if err := validateSeedRuleNode(childObject, fmt.Sprintf("%s.rules[%d]", path, index), depth+1, leaves, maxLeaves, maxDepth); err != nil {
				return err
			}
		}
	case "Composite":
		if err := checkSeedRuleKeys(object, path, "type", "rule", "condition"); err != nil {
			return err
		}
		rawChild, exists := object["rule"]
		if !exists {
			return fmt.Errorf("%s 缺少 rule", path)
		}
		childObject, ok := rawChild.(map[string]any)
		if !ok || len(childObject) == 0 {
			return fmt.Errorf("%s.rule 不能为空规则对象", path)
		}
		if err := validateSeedRuleCompositeCondition(object["condition"], path+".condition"); err != nil {
			return err
		}
		if err := validateSeedRuleNode(childObject, path+".rule", depth+1, leaves, maxLeaves, maxDepth); err != nil {
			return err
		}
	case "SpectrDistance":
		if err := checkSeedRuleKeys(object, path, "type", "spectr", "countCondition", "distanceCondition"); err != nil {
			return err
		}
		if err := leaf(); err != nil {
			return err
		}
		if _, err := requireSeedRuleString(object, "spectr", path, seedRuleSpectrs); err != nil {
			return err
		}
		if err := validateSeedRuleThreshold(object["countCondition"], path+".countCondition", true); err != nil {
			return err
		}
		if err := validateSeedRuleThreshold(object["distanceCondition"], path+".distanceCondition", false); err != nil {
			return err
		}
	case "StarType":
		if err := checkSeedRuleKeys(object, path, "type", "starType"); err != nil {
			return err
		}
		if err := leaf(); err != nil {
			return err
		}
		if err := requireSeedRuleStringArray(object, "starType", path, seedRuleStarTypes, len(seedRuleStarTypes)); err != nil {
			return err
		}
	case "Spectr":
		if err := checkSeedRuleKeys(object, path, "type", "spectr"); err != nil {
			return err
		}
		if err := leaf(); err != nil {
			return err
		}
		if err := requireSeedRuleStringArray(object, "spectr", path, seedRuleSpectrs, len(seedRuleSpectrs)); err != nil {
			return err
		}
	case "Luminosity", "DysonRadius", "SatelliteCount", "TidalLockCount", "BirthDistance":
		if err := checkSeedRuleKeys(object, path, "type", "condition"); err != nil {
			return err
		}
		if err := leaf(); err != nil {
			return err
		}
		if err := validateSeedRuleCondition(object["condition"], path); err != nil {
			return err
		}
	case "HiveCount":
		if err := checkSeedRuleKeys(object, path, "type", "initial", "condition"); err != nil {
			return err
		}
		if err := leaf(); err != nil {
			return err
		}
		if err := requireSeedRuleBool(object, "initial", path); err != nil {
			return err
		}
		if err := validateSeedRuleThreshold(object["condition"], path+".condition", true); err != nil {
			return err
		}
	case "AverageVeinAmount", "VeinAmount":
		keys := []string{"type", "vein", "condition"}
		if object["type"] == "VeinAmount" {
			keys = append(keys, "useActual")
			if err := requireSeedRuleBool(object, "useActual", path); err != nil {
				return err
			}
		}
		if err := checkSeedRuleKeys(object, path, keys...); err != nil {
			return err
		}
		if err := leaf(); err != nil {
			return err
		}
		if _, err := requireSeedRuleString(object, "vein", path, seedRuleVeinTypes); err != nil {
			return err
		}
		if err := validateSeedRuleCondition(object["condition"], path); err != nil {
			return err
		}
	case "PlanetCount":
		if err := checkSeedRuleKeys(object, path, "type", "excludeGiant", "condition"); err != nil {
			return err
		}
		if err := leaf(); err != nil {
			return err
		}
		if err := requireSeedRuleBool(object, "excludeGiant", path); err != nil {
			return err
		}
		if err := validateSeedRuleCondition(object["condition"], path); err != nil {
			return err
		}
	case "PlanetInDysonCount":
		if err := checkSeedRuleKeys(object, path, "type", "includeGiant", "condition"); err != nil {
			return err
		}
		if err := leaf(); err != nil {
			return err
		}
		if err := requireSeedRuleBool(object, "includeGiant", path); err != nil {
			return err
		}
		if err := validateSeedRuleCondition(object["condition"], path); err != nil {
			return err
		}
	case "GasCount":
		if err := checkSeedRuleKeys(object, path, "type", "ice", "condition"); err != nil {
			return err
		}
		if err := leaf(); err != nil {
			return err
		}
		if err := optionalSeedRuleBool(object, "ice", path); err != nil {
			return err
		}
		if err := validateSeedRuleCondition(object["condition"], path); err != nil {
			return err
		}
	case "GasRate":
		if err := checkSeedRuleKeys(object, path, "type", "gasType", "condition"); err != nil {
			return err
		}
		if err := leaf(); err != nil {
			return err
		}
		if _, err := requireSeedRuleInteger(object, "gasType", path, seedRuleGasTypes); err != nil {
			return err
		}
		if err := validateSeedRuleCondition(object["condition"], path); err != nil {
			return err
		}
	case "OceanType":
		if err := checkSeedRuleKeys(object, path, "type", "oceanType"); err != nil {
			return err
		}
		if err := leaf(); err != nil {
			return err
		}
		if _, err := requireSeedRuleInteger(object, "oceanType", path, seedRuleOceanTypes); err != nil {
			return err
		}
	case "ThemeId":
		if err := checkSeedRuleKeys(object, path, "type", "themeIds", "negate"); err != nil {
			return err
		}
		if err := leaf(); err != nil {
			return err
		}
		if err := optionalSeedRuleBool(object, "negate", path); err != nil {
			return err
		}
		rawThemes, exists := object["themeIds"]
		if !exists {
			return fmt.Errorf("%s 缺少 themeIds", path)
		}
		themes, ok := rawThemes.([]any)
		if !ok || len(themes) == 0 {
			return fmt.Errorf("%s.themeIds 必须为非空数组", path)
		}
		if len(themes) > 25 {
			return fmt.Errorf("%s.themeIds 最多包含 25 项", path)
		}
		seen := make(map[int]bool, len(themes))
		for index, item := range themes {
			number, ok := item.(float64)
			if !ok || math.Trunc(number) != number || number < 1 || number > 25 {
				return fmt.Errorf("%s.themeIds[%d] 必须为 1 到 25 的整数", path, index)
			}
			value := int(number)
			if seen[value] {
				return fmt.Errorf("%s.themeIds[%d] 重复", path, index)
			}
			seen[value] = true
		}
	case "Birth":
		if err := checkSeedRuleKeys(object, path, "type"); err != nil {
			return err
		}
		if err := leaf(); err != nil {
			return err
		}
	case "XDistance":
		if err := checkSeedRuleKeys(object, path, "type", "all", "condition"); err != nil {
			return err
		}
		if err := leaf(); err != nil {
			return err
		}
		if err := requireSeedRuleBool(object, "all", path); err != nil {
			return err
		}
		if err := validateSeedRuleCondition(object["condition"], path); err != nil {
			return err
		}
	}
	return nil
}

func normalizeStarSelector(input seedStarSelectorArg, starCount int) ([]int, error) {
	rulePresent := len(bytes.TrimSpace(input.Rule)) > 0 && !bytes.Equal(bytes.TrimSpace(input.Rule), []byte("null"))
	if len(input.StarNumbers) == 0 && !rulePresent {
		return nil, errors.New("starSelector 至少需要提供 starNumbers 或 rule")
	}
	if len(input.StarNumbers) > maxSeedStarNumbers {
		return nil, fmt.Errorf("starSelector.starNumbers 最多支持 %d 个", maxSeedStarNumbers)
	}
	seen := make(map[int]bool, len(input.StarNumbers))
	result := make([]int, 0, len(input.StarNumbers))
	for _, number := range input.StarNumbers {
		if number < 1 || number > starCount {
			return nil, fmt.Errorf("starSelector.starNumbers 必须在 1 到 %d 之间", starCount)
		}
		if seen[number] {
			return nil, errors.New("starSelector.starNumbers 不能重复")
		}
		seen[number] = true
		result = append(result, number)
	}
	if rulePresent {
		if _, err := validateSeedRuleRaw(input.Rule, "starSelector.rule"); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func normalizeSeedInclude(values []string) ([]string, error) {
	if len(values) == 0 {
		return nil, errors.New("include 至少需要一项")
	}
	allowed := map[string]bool{
		"galaxyResources": true,
		"stars":           true,
		"planets":         true,
		"veins":           true,
		"gases":           true,
	}
	seen := make(map[string]bool, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if !allowed[value] {
			return nil, fmt.Errorf("include 包含不支持的值：%s", value)
		}
		if seen[value] {
			return nil, fmt.Errorf("include 包含重复项：%s", value)
		}
		seen[value] = true
		result = append(result, value)
	}
	return result, nil
}

func normalizeSeedPlanetFilter(input *seedPlanetFilterArg, include []string) (*seedPlanetFilterArg, error) {
	needsPlanetFilter := false
	for _, value := range include {
		if value == "planets" || value == "veins" || value == "gases" {
			needsPlanetFilter = true
			break
		}
	}
	if input == nil {
		if needsPlanetFilter {
			return nil, errors.New("include 包含行星内容时必须提供 planetFilter")
		}
		return nil, nil
	}
	hasOther := len(input.PlanetNumbers) > 0 || len(input.Types) > 0 || len(input.ThemeIDs) > 0 || len(input.OceanTypes) > 0 || len(input.GasTypes) > 0 || len(input.VeinTypes) > 0
	if input.All && hasOther {
		return nil, errors.New("planetFilter.all 不能与其他筛选条件同时使用")
	}
	if !input.All && !hasOther {
		return nil, errors.New("planetFilter 至少需要一项筛选条件，或显式设置 all=true")
	}
	if len(input.PlanetNumbers) > maxSeedPlanetNumbers {
		return nil, fmt.Errorf("planetFilter.planetNumbers 最多支持 %d 个", maxSeedPlanetNumbers)
	}
	allowedTypes := map[string]bool{"Vocano": true, "Desert": true, "Gas": true, "Ocean": true, "Ice": true, "None": true}
	for _, value := range input.Types {
		if !allowedTypes[value] {
			return nil, fmt.Errorf("planetFilter.types 包含不支持的值：%s", value)
		}
	}
	if len(input.ThemeIDs) > maxSeedThemeIDs {
		return nil, fmt.Errorf("planetFilter.themeIds 最多支持 %d 个", maxSeedThemeIDs)
	}
	for _, value := range input.ThemeIDs {
		if value < 1 || value > 25 {
			return nil, errors.New("planetFilter.themeIds 必须在 1 到 25 之间")
		}
	}
	for _, value := range input.OceanTypes {
		if value != 0 && value != -2 && value != -1 && value != 1000 && value != 1116 {
			return nil, fmt.Errorf("planetFilter.oceanTypes 包含不支持的值：%d", value)
		}
	}
	for _, value := range input.GasTypes {
		if value != 1011 && value != 1120 && value != 1121 {
			return nil, fmt.Errorf("planetFilter.gasTypes 包含不支持的值：%d", value)
		}
	}
	allowedVeins := map[string]bool{
		"Iron": true, "Copper": true, "Silicium": true, "Titanium": true, "Stone": true, "Coal": true, "Oil": true,
		"Fireice": true, "Diamond": true, "Fractal": true, "Crysrub": true, "Grat": true, "Bamboo": true, "Mag": true,
	}
	for _, value := range input.VeinTypes {
		if !allowedVeins[value] {
			return nil, fmt.Errorf("planetFilter.veinTypes 包含不支持的值：%s", value)
		}
	}
	return input, nil
}

func normalizeSeedLimits(input seedLimitsArg) (seedLimitsArg, error) {
	result := seedLimitsArg{
		MaxStars:          input.MaxStars,
		MaxPlanetsPerStar: input.MaxPlanetsPerStar,
		MaxVeinsPerPlanet: input.MaxVeinsPerPlanet,
		MaxResourceItems:  input.MaxResourceItems,
	}
	if result.MaxStars == 0 {
		result.MaxStars = defaultSeedMaxStars
	}
	if result.MaxStars < 1 || result.MaxStars > maxSeedMaxStars {
		return seedLimitsArg{}, fmt.Errorf("limits.maxStars 必须在 1 到 %d 之间", maxSeedMaxStars)
	}
	if result.MaxPlanetsPerStar == 0 {
		result.MaxPlanetsPerStar = defaultSeedMaxPlanets
	}
	if result.MaxPlanetsPerStar < 1 || result.MaxPlanetsPerStar > maxSeedMaxPlanets {
		return seedLimitsArg{}, fmt.Errorf("limits.maxPlanetsPerStar 必须在 1 到 %d 之间", maxSeedMaxPlanets)
	}
	if result.MaxVeinsPerPlanet == 0 {
		result.MaxVeinsPerPlanet = defaultSeedMaxVeins
	}
	if result.MaxVeinsPerPlanet < 1 || result.MaxVeinsPerPlanet > maxSeedMaxVeins {
		return seedLimitsArg{}, fmt.Errorf("limits.maxVeinsPerPlanet 必须在 1 到 %d 之间", maxSeedMaxVeins)
	}
	if result.MaxResourceItems == 0 {
		result.MaxResourceItems = defaultSeedMaxResources
	}
	if result.MaxResourceItems < 1 || result.MaxResourceItems > maxSeedMaxResources {
		return seedLimitsArg{}, fmt.Errorf("limits.maxResourceItems 必须在 1 到 %d 之间", maxSeedMaxResources)
	}
	return result, nil
}
