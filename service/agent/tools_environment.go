package agent

// 文件职责：实现环境、数据集与开服状态类只读工具 Handler。
// 使用：工具注册表注册 R1、R5～R11；模型通过 MCP 查询应用状态、资源库、数据集与无头服务器信息。
// 边界：不执行写入、不返回完整文件路径列表或全量配方数据。

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/core"
	agentToolkit "DysonSphereBox/helper/agent/toolkit"
)

// appStatusArgs 职责：get_app_status 参数（空对象）；使用：参数解码；边界：无字段。
type appStatusArgs struct{}

// queryArgs 职责：带 query 的列表查询参数；使用：资源列表工具；边界：query 最长 100 字符。
type queryArgs struct {
	// Query 职责：名称过滤关键词；使用：传给服务查询；边界：可为空。
	Query string `json:"query"`
}

// blueprintListArgs 职责：list_blueprints 参数；使用：蓝图目录查询；边界：parentId 为空表示根目录。
type blueprintListArgs struct {
	// ParentID 职责：父目录标识；使用：ListBlueprints；边界：可为空。
	ParentID string `json:"parentId"`
	// Query 职责：名称过滤关键词；使用：ListBlueprints；边界：最长 100 字符。
	Query string `json:"query"`
}

// describeDatasetArgs 职责：describe_dataset 参数；使用：数据集摘要查询；边界：key 仅支持原版。
type describeDatasetArgs struct {
	// Key 职责：数据集键；使用：LoadVanillaDataset；边界：默认 Vanilla。
	Key string `json:"key"`
	// Query 职责：物品名称过滤；使用：返回匹配物品；边界：可为空。
	Query string `json:"query"`
	// Limit 职责：返回物品数量上限；使用：结果裁剪；边界：1～50，默认 20。
	Limit int `json:"limit"`
}

// readHeadlessLogArgs 职责：read_headless_log 参数；使用：日志尾部读取；边界：lines 1～200。
type readHeadlessLogArgs struct {
	// Source 职责：日志源标识；使用：ReadServerLog；边界：为空使用默认日志源。
	Source string `json:"source"`
	// Lines 职责：返回的最大行数；使用：尾部截取；边界：默认 80。
	Lines int `json:"lines"`
}

// environmentToolSpecs 返回环境与只读状态类工具规格。
// 使用：allToolSpecs 汇总；边界：全部为只读工具。
func (s *AgentService) environmentToolSpecs() []toolSpec {
	empty := agentToolkit.Schema(map[string]any{})
	querySchema := agentToolkit.Schema(map[string]any{
		"query": map[string]any{"type": "string", "maxLength": 100},
	})
	return []toolSpec{
		s.readOnlySpec("get_app_status", "获取应用版本、配置状态、资源库计数与无头服务器状态摘要", empty, s.toolGetAppStatus),
		s.readOnlySpec("list_environment_overview", "获取本地资源库 Mod、蓝图、存档数量与环境目录摘要", empty, s.toolListEnvironmentOverview),
		s.readOnlySpec("list_blueprints", "查询本地蓝图与文件夹列表", agentToolkit.Schema(map[string]any{
			"parentId": map[string]any{"type": "string", "maxLength": 120},
			"query":    map[string]any{"type": "string", "maxLength": 100},
		}), s.toolListBlueprints),
		s.readOnlySpec("list_saves", "查询本机存档列表", querySchema, s.toolListSaves),
		s.readOnlySpec("list_datasets", "列出可用量化数据集（一期仅原版）", empty, s.toolListDatasets),
		s.readOnlySpec("describe_dataset", "查询数据集摘要与匹配物品列表，不返回全量配方", agentToolkit.Schema(map[string]any{
			"key":   map[string]any{"type": "string", "maxLength": 64},
			"query": map[string]any{"type": "string", "maxLength": 100},
			"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "default": 20},
		}), s.toolDescribeDataset),
		s.readOnlySpec("get_headless_status", "查询 Nebula 无头服务器环境与进程状态摘要", empty, s.toolGetHeadlessStatus),
		s.readOnlySpec("read_headless_log", "读取无头服务器日志尾部，最多 200 行且返回文本不超过 4 KiB", agentToolkit.Schema(map[string]any{
			"source": map[string]any{"type": "string", "maxLength": 64},
			"lines":  map[string]any{"type": "integer", "minimum": 1, "maximum": 200, "default": 80},
		}), s.toolReadHeadlessLog),
	}
}

// toolGetAppStatus 返回应用与运行环境总览。
// 使用：get_app_status；边界：环境或开服检测失败时在摘要中给出错误文本，不 panic。
func (s *AgentService) toolGetAppStatus(ctx context.Context, args json.RawMessage) (any, error) {
	if err := agentToolkit.Decode(args, &appStatusArgs{}); err != nil {
		return nil, err
	}
	gameDir := ""
	if value, err := core.InitConfigUnit("Game", "StartupFilePath").Get(); err == nil {
		gameDir = strings.TrimSpace(value)
	}
	result := map[string]any{
		"version":           core.Version,
		"gameDirConfigured": gameDir != "",
		"toolCount":         len(s.enabledToolSpecs()),
	}
	if s.Deps.Environment != nil {
		if overview, err := s.Deps.Environment.GetOverview(); err == nil {
			result["libraryCounts"] = overview.LibraryCounts
		} else {
			result["environmentError"] = err.Error()
		}
	}
	if s.Deps.Headless != nil {
		if status, err := s.Deps.Headless.GetEnvironmentStatus(); err == nil && status != nil {
			result["headless"] = map[string]any{
				"ready":          status.Ready,
				"processRunning": status.ProcessRunning,
				"processId":      status.ProcessID,
				"hostPort":       status.HostPort,
				"serverArchive":  status.ServerArchive,
				"nebulaReady":    status.NebulaReady,
				"portListening":  status.PortListening,
			}
		} else if err != nil {
			result["headlessError"] = err.Error()
		}
	}
	return result, nil
}

// toolListEnvironmentOverview 返回资源库概览摘要。
// 使用：list_environment_overview；边界：不返回完整路径列表，根目录未确认时返回服务错误。
func (s *AgentService) toolListEnvironmentOverview(ctx context.Context, args json.RawMessage) (any, error) {
	if err := agentToolkit.Decode(args, &appStatusArgs{}); err != nil {
		return nil, err
	}
	if s.Deps.Environment == nil {
		return nil, errors.New("环境管理服务不可用")
	}
	overview, err := s.Deps.Environment.GetOverview()
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"libraryCounts": overview.LibraryCounts,
		"modRoot": map[string]any{
			"path":        overview.ModRoot.Path,
			"exists":      overview.ModRoot.Exists,
			"needConfirm": overview.ModRoot.NeedConfirm,
		},
		"blueprintRoot": map[string]any{
			"path":        overview.BlueprintRoot.Path,
			"exists":      overview.BlueprintRoot.Exists,
			"needConfirm": overview.BlueprintRoot.NeedConfirm,
		},
		"saveRoot": map[string]any{
			"path":        overview.SaveRoot.Path,
			"exists":      overview.SaveRoot.Exists,
			"needConfirm": overview.SaveRoot.NeedConfirm,
		},
		"initialSync": overview.InitialSync,
	}, nil
}

// toolListBlueprints 返回本地蓝图摘要列表。
// 使用：list_blueprints；边界：最多返回 50 条，超出标记 truncated。
func (s *AgentService) toolListBlueprints(ctx context.Context, args json.RawMessage) (any, error) {
	var input blueprintListArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	if s.Deps.Environment == nil {
		return nil, errors.New("环境管理服务不可用")
	}
	page, err := s.Deps.Environment.ListBlueprints(strings.TrimSpace(input.ParentID), strings.TrimSpace(input.Query))
	if err != nil {
		return nil, err
	}
	const limit = 50
	total := len(page.Items)
	items := make([]map[string]any, 0, min(total, limit))
	for index, item := range page.Items {
		if index >= limit {
			break
		}
		items = append(items, map[string]any{
			"id":        item.ID,
			"name":      item.Name,
			"type":      item.Type,
			"state":     item.State,
			"updatedAt": item.UpdatedAt.Format(time.RFC3339),
		})
	}
	return map[string]any{"items": items, "total": total, "truncated": total > limit, "page": map[string]any{
		"totalBlueprints": page.TotalBlueprints, "enabledBlueprints": page.EnabledBlueprints, "totalFolders": page.TotalFolders,
	}}, nil
}

// toolListSaves 返回本机存档摘要列表。
// 使用：list_saves；边界：最多 50 条，仅返回 ID、名称与修改时间。
func (s *AgentService) toolListSaves(ctx context.Context, args json.RawMessage) (any, error) {
	var input queryArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	if s.Deps.Environment == nil {
		return nil, errors.New("环境管理服务不可用")
	}
	saves, err := s.Deps.Environment.ListSaves(strings.TrimSpace(input.Query))
	if err != nil {
		return nil, err
	}
	const limit = 50
	items := make([]map[string]any, 0, min(len(saves), limit))
	for index, item := range saves {
		if index >= limit {
			break
		}
		items = append(items, map[string]any{
			"id":        item.ID,
			"name":      item.Name,
			"updatedAt": item.LastModifiedAt.Format(time.RFC3339),
		})
	}
	return map[string]any{"items": items, "total": len(saves), "truncated": len(saves) > limit}, nil
}

// toolListDatasets 返回可用数据集摘要。
// 使用：list_datasets；边界：加载失败返回 Status 错误。
func (s *AgentService) toolListDatasets(ctx context.Context, args json.RawMessage) (any, error) {
	if err := agentToolkit.Decode(args, &appStatusArgs{}); err != nil {
		return nil, err
	}
	if s.Deps.Factory == nil {
		return nil, errors.New("量化服务不可用")
	}
	response := s.Deps.Factory.ListDatasets()
	if response.Status.Code != "" && response.Status.Code != "OK" {
		return nil, errors.New(response.Status.Message)
	}
	items := make([]map[string]any, 0, len(response.Data))
	for _, info := range response.Data {
		items = append(items, map[string]any{
			"key": info.Key, "name": info.Name, "gameVersion": info.GameVersion,
			"dataVersion": info.DataVersion, "itemCount": info.ItemCount, "recipeCount": info.RecipeCount,
		})
	}
	return map[string]any{"items": items}, nil
}

// toolDescribeDataset 返回数据集摘要与匹配物品。
// 使用：describe_dataset；边界：仅支持原版数据集，最多返回 50 条物品且不返回配方。
func (s *AgentService) toolDescribeDataset(ctx context.Context, args json.RawMessage) (any, error) {
	var input describeDatasetArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	key := strings.TrimSpace(input.Key)
	if key == "" {
		key = "Vanilla"
	}
	if !strings.EqualFold(key, "Vanilla") {
		return nil, errors.New("一期仅支持原版 Vanilla 数据集")
	}
	if input.Limit == 0 {
		input.Limit = 20
	}
	if input.Limit < 1 || input.Limit > 50 {
		return nil, errors.New("limit 必须在 1 到 50 之间")
	}
	if s.Deps.Factory == nil {
		return nil, errors.New("量化服务不可用")
	}
	response := s.Deps.Factory.DescribeDataset(key)
	if response.Status.Code != "" && response.Status.Code != "OK" {
		return nil, errors.New(response.Status.Message)
	}
	if response.Data == nil {
		return nil, errors.New("数据集加载失败")
	}
	query := strings.ToLower(strings.TrimSpace(input.Query))
	items := make([]map[string]any, 0, input.Limit)
	total := 0
	for _, item := range response.Data.Items {
		if query != "" && !strings.Contains(strings.ToLower(item.Name), query) {
			continue
		}
		total++
		if len(items) < input.Limit {
			items = append(items, map[string]any{"id": item.ID, "name": item.Name, "type": item.Type})
		}
	}
	return map[string]any{
		"info":      response.Data.Info,
		"items":     items,
		"itemTotal": total,
		"truncated": total > len(items),
		"recipes":   len(response.Data.Recipes),
	}, nil
}

// toolGetHeadlessStatus 返回无头服务器状态摘要。
// 使用：get_headless_status；边界：检测失败返回服务错误。
func (s *AgentService) toolGetHeadlessStatus(ctx context.Context, args json.RawMessage) (any, error) {
	if err := agentToolkit.Decode(args, &appStatusArgs{}); err != nil {
		return nil, err
	}
	if s.Deps.Headless == nil {
		return nil, errors.New("开服服务不可用")
	}
	status, err := s.Deps.Headless.GetEnvironmentStatus()
	if err != nil {
		return nil, err
	}
	if status == nil {
		return nil, errors.New("未获取到开服状态")
	}
	return map[string]any{
		"ready":          status.Ready,
		"nebulaReady":    status.NebulaReady,
		"processRunning": status.ProcessRunning,
		"processId":      status.ProcessID,
		"uptimeSeconds":  status.UptimeSeconds,
		"hostPort":       status.HostPort,
		"tcpListening":   status.TCPListening,
		"udpListening":   status.UDPListening,
		"portListening":  status.PortListening,
		"serverArchive":  status.ServerArchive,
		"gameDir":        status.GameDir,
		"issues":         status.Issues,
	}, nil
}

// toolReadHeadlessLog 读取无头服务器日志尾部。
// 使用：read_headless_log；边界：最多 200 行，返回文本不超过 4 KiB 并带截断标记。
func (s *AgentService) toolReadHeadlessLog(ctx context.Context, args json.RawMessage) (any, error) {
	var input readHeadlessLogArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	if input.Lines == 0 {
		input.Lines = 80
	}
	if input.Lines < 1 || input.Lines > 200 {
		return nil, errors.New("lines 必须在 1 到 200 之间")
	}
	if s.Deps.Headless == nil {
		return nil, errors.New("开服服务不可用")
	}
	snapshot, err := s.Deps.Headless.ReadServerLog(strings.TrimSpace(input.Source))
	if err != nil {
		return nil, err
	}
	if snapshot == nil {
		return nil, errors.New("未获取到日志")
	}
	lines := make([]string, 0, len(snapshot.Lines))
	for _, line := range snapshot.Lines {
		lines = append(lines, line.Content)
	}
	if len(lines) > input.Lines {
		lines = lines[len(lines)-input.Lines:]
	}
	text := strings.Join(lines, "\n")
	truncated := snapshot.Truncated
	if len(text) > agentConstant.MaxLogTailBytes {
		cut := len(text) - agentConstant.MaxLogTailBytes
		for cut < len(text) && (text[cut]&0xC0) == 0x80 {
			cut++
		}
		text = text[cut:]
		truncated = true
	}
	source := strings.TrimSpace(input.Source)
	if source == "" {
		source = "default"
	}
	return map[string]any{"text": text, "truncated": truncated, "source": source, "exists": snapshot.Exists}, nil
}
