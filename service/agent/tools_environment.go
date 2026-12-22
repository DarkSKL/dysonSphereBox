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

// environmentOperationIDArgs 职责：get_environment_operation 参数；使用：按操作记录 ID 查询；边界：必须为正整数。
type environmentOperationIDArgs struct {
	// ID 职责：环境操作记录 ID；使用：GetOperation；边界：必须大于 0。
	ID uint `json:"id"`
}

// toolGetAppStatus 返回应用与运行环境总览。
// 使用：get_app_status；边界：环境或开服检测失败时在摘要中给出错误文本，不 panic。
// @mcp:tool
// @mcp:name get_app_status
// @mcp:description 获取应用版本、配置状态、资源库计数与无头服务器状态摘要
// @mcp:domain read
// @mcp:access read
// @mcp:schema schemaEmpty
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
// @mcp:tool
// @mcp:name list_environment_overview
// @mcp:description 获取本地资源库 Mod、蓝图、存档数量与环境目录摘要
// @mcp:domain read
// @mcp:access read
// @mcp:schema schemaEmpty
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
// @mcp:tool
// @mcp:name list_blueprints
// @mcp:description 查询本地蓝图与文件夹列表
// @mcp:domain read
// @mcp:access read
// @mcp:schema schemaListBlueprints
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
// @mcp:tool
// @mcp:name list_saves
// @mcp:description 查询本机存档列表
// @mcp:domain read
// @mcp:access read
// @mcp:schema schemaQuery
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
// @mcp:tool
// @mcp:name list_datasets
// @mcp:description 列出可用量化数据集（一期仅原版）
// @mcp:domain read
// @mcp:access read
// @mcp:schema schemaEmpty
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
// @mcp:tool
// @mcp:name describe_dataset
// @mcp:description 查询数据集摘要与匹配物品列表，不返回全量配方
// @mcp:domain read
// @mcp:access read
// @mcp:schema schemaDescribeDataset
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
// @mcp:tool
// @mcp:name get_headless_status
// @mcp:description 查询 Nebula 无头服务器环境与进程状态摘要
// @mcp:domain read
// @mcp:access read
// @mcp:schema schemaEmpty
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
// @mcp:tool
// @mcp:name read_headless_log
// @mcp:description 读取无头服务器日志尾部，最多 200 行且返回文本不超过 4 KiB
// @mcp:domain read
// @mcp:access read
// @mcp:schema schemaReadHeadlessLog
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

// toolGetModDetail 返回本地资源库指定 Mod 的详情摘要。
// 使用：get_mod_detail；边界：只读资源库镜像，不查询远端市场，不返回完整 manifest 原文。
// @mcp:tool
// @mcp:name get_mod_detail
// @mcp:description 查询本地资源库指定 Mod 的详情，包括版本、作者、依赖、支持状态与说明摘要
// @mcp:domain read
// @mcp:access read
// @mcp:schema schemaItemID
func (s *AgentService) toolGetModDetail(ctx context.Context, args json.RawMessage) (any, error) {
	var input itemIDArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	itemID := strings.TrimSpace(input.ItemID)
	if itemID == "" {
		return nil, errors.New("itemId 不能为空，请先调用 list_environment_mods 获取")
	}
	if s.Deps.Environment == nil {
		return nil, errors.New("环境管理服务不可用")
	}
	detail, err := s.Deps.Environment.GetModDetail(itemID)
	if err != nil {
		return nil, err
	}
	const dependencyLimit = 50
	dependencies := make([]map[string]any, 0, min(len(detail.Dependencies), dependencyLimit))
	for index, dependency := range detail.Dependencies {
		if index >= dependencyLimit {
			break
		}
		dependencies = append(dependencies, map[string]any{"name": dependency.Name, "version": dependency.Version})
	}
	return map[string]any{
		"itemId":                detail.ID,
		"name":                  detail.Name,
		"version":               detail.Version,
		"author":                detail.Author,
		"description":           agentToolkit.Shorten(detail.Description, 500),
		"websiteUrl":            detail.WebsiteURL,
		"dependencies":          dependencies,
		"dependenciesTruncated": len(detail.Dependencies) > dependencyLimit,
		"libraryPath":           detail.LibraryPath,
		"supported":             detail.Supported,
		"warning":               detail.Warning,
	}, nil
}

// toolGetBlueprintDetail 返回本地蓝图文件的详情摘要。
// 使用：get_blueprint_detail；边界：不返回完整蓝图编码、预览编码与球面模型明细，只返回统计摘要。
// @mcp:tool
// @mcp:name get_blueprint_detail
// @mcp:description 查询本地蓝图文件的详情摘要（类型、蓝图类别、区域/建筑统计与元信息），不返回完整蓝图编码；文件夹不支持详情
// @mcp:domain read
// @mcp:access read
// @mcp:schema schemaItemID
func (s *AgentService) toolGetBlueprintDetail(ctx context.Context, args json.RawMessage) (any, error) {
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
	detail, err := s.Deps.Environment.GetBlueprintDetail(itemID)
	if err != nil {
		return nil, err
	}
	updatedAt := ""
	if !detail.Item.UpdatedAt.IsZero() {
		updatedAt = detail.Item.UpdatedAt.Format(time.RFC3339)
	}
	item := map[string]any{
		"itemId":        detail.Item.ID,
		"parentId":      detail.Item.ParentID,
		"type":          detail.Item.Type,
		"name":          detail.Item.Name,
		"state":         detail.Item.State,
		"sizeBytes":     detail.Item.SizeBytes,
		"updatedAt":     updatedAt,
		"relativePath":  detail.Item.RelativePath,
		"extension":     detail.Item.Extension,
		"blueprintKind": detail.Item.BlueprintKind,
	}
	payload := map[string]any{
		"kind":        detail.Kind,
		"item":        item,
		"libraryPath": detail.LibraryPath,
		"codeBytes":   len(detail.Code),
	}
	if detail.Kind == "sphere" && detail.Sphere != nil {
		payload["sphere"] = map[string]any{
			"type":        detail.Sphere.Type,
			"gameVersion": detail.Sphere.GameVersion,
			"layerCount":  len(detail.Sphere.Layers),
			"orbitCount":  len(detail.Sphere.Orbits),
		}
		return payload, nil
	}
	payload["summary"] = map[string]any{
		"areaCount":          detail.Parsed.Summary.AreaCount,
		"buildingCount":      detail.Parsed.Summary.BuildingCount,
		"connectionCount":    detail.Parsed.Summary.ConnectionCount,
		"parameterizedCount": detail.Parsed.Summary.ParameterizedCount,
		"contentCount":       detail.Parsed.Summary.ContentCount,
	}
	payload["meta"] = map[string]any{
		"title":       detail.Parsed.Meta.Title,
		"gameVersion": detail.Parsed.Meta.GameVersion,
		"createdAt":   detail.Parsed.Meta.CreatedAt,
	}
	const groupLimit = 20
	groups := make([]map[string]any, 0, min(len(detail.Parsed.Summary.ItemGroups), groupLimit))
	for index, group := range detail.Parsed.Summary.ItemGroups {
		if index >= groupLimit {
			break
		}
		groups = append(groups, map[string]any{"itemId": group.ItemID, "itemName": group.ItemName, "count": group.Count})
	}
	payload["itemGroups"] = groups
	payload["itemGroupsTruncated"] = len(detail.Parsed.Summary.ItemGroups) > groupLimit
	return payload, nil
}

// toolGetEnvironmentOperation 返回环境操作记录摘要。
// 使用：get_environment_operation；边界：detail 超过 4 KiB 时只返回长度与截断标记，不返回文件系统路径。
// @mcp:tool
// @mcp:name get_environment_operation
// @mcp:description 按操作 ID 查询环境管理操作的状态、消息与结果摘要；detail 过长时截断
// @mcp:domain read
// @mcp:access read
// @mcp:schema schemaEnvironmentOperationID
func (s *AgentService) toolGetEnvironmentOperation(ctx context.Context, args json.RawMessage) (any, error) {
	var input environmentOperationIDArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	if input.ID == 0 {
		return nil, errors.New("id 必须为正整数")
	}
	if s.Deps.Environment == nil {
		return nil, errors.New("环境管理服务不可用")
	}
	operation, err := s.Deps.Environment.GetOperation(input.ID)
	if err != nil {
		return nil, err
	}
	payload := map[string]any{
		"id":        operation.ID,
		"operation": operation.Operation,
		"kind":      operation.Kind,
		"itemId":    operation.ItemID,
		"status":    operation.Status,
		"message":   operation.Message,
		"createdAt": operation.CreatedAt.Format(time.RFC3339),
	}
	const detailLimit = 4096
	if len(operation.Detail) > 0 {
		if len(operation.Detail) > detailLimit {
			payload["detailBytes"] = len(operation.Detail)
			payload["detailTruncated"] = true
		} else {
			payload["detail"] = operation.Detail
		}
	}
	return payload, nil
}

// toolListHeadlessArchives 返回开服可选存档摘要。
// 使用：list_headless_archives；边界：最多返回 100 条，只读存档目录，不保存开服配置。
// @mcp:tool
// @mcp:name list_headless_archives
// @mcp:description 列出开服可选的本地服务器存档名称、大小与修改时间；只读，不修改开服配置
// @mcp:domain read
// @mcp:access read
// @mcp:schema schemaEmpty
func (s *AgentService) toolListHeadlessArchives(ctx context.Context, args json.RawMessage) (any, error) {
	if err := agentToolkit.Decode(args, &emptyArgs{}); err != nil {
		return nil, err
	}
	if s.Deps.Headless == nil {
		return nil, errors.New("开服服务不可用")
	}
	archives, err := s.Deps.Headless.ListServerArchives()
	if err != nil {
		return nil, err
	}
	const limit = 100
	items := make([]map[string]any, 0, min(len(archives), limit))
	for index, archive := range archives {
		if index >= limit {
			break
		}
		items = append(items, map[string]any{
			"name":           archive.Name,
			"sizeBytes":      archive.SizeBytes,
			"lastModifiedAt": archive.LastModifiedAt,
		})
	}
	return map[string]any{"items": items, "total": len(archives), "truncated": len(archives) > limit}, nil
}
