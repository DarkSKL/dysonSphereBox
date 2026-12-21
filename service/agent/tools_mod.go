package agent

// 文件职责：实现 Mod 市场、安装/更新/卸载、资源库 Mod 启停与开服启停工具 Handler。
// 使用：工具注册表按 Mod 写入权限域注册；模型通过 MCP 完成插件增删改查与开服操作。
// 边界：不直接下载、解压或修改文件；安装事务、冲突恢复与取消语义完全复用现有服务。

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	agentConstant "DysonSphereBox/constant/agent"
	agentToolkit "DysonSphereBox/helper/agent/toolkit"
	"DysonSphereBox/service/environment"
)

// searchModsArgs 职责：search_mods 参数；使用：Thunderstore 搜索；边界：pageSize 1～20。
type searchModsArgs struct {
	// Keyword 职责：搜索关键词；使用：远端查询；边界：必填，最长 100 字符。
	Keyword string `json:"keyword"`
	// Page 职责：页码；使用：分页；边界：默认 1。
	Page int `json:"page"`
	// PageSize 职责：每页条数；使用：分页；边界：1～20，默认 10。
	PageSize int `json:"pageSize"`
}

// installModArgs 职责：install_mod 参数；使用：解析并安装 Thunderstore 包；边界：version 可为空。
type installModArgs struct {
	// Namespace 职责：包命名空间；使用：解析远端包；边界：必填。
	Namespace string `json:"namespace"`
	// Name 职责：包名；使用：解析远端包；边界：必填。
	Name string `json:"name"`
	// Version 职责：目标版本；使用：解析远端包；边界：为空使用最新版。
	Version string `json:"version"`
}

// continueInstallArgs 职责：continue_install 参数；使用：处理安装冲突；边界：action 仅 overwrite/skip/fail。
type continueInstallArgs struct {
	// PackageKey 职责：安装包 key；使用：定位安装会话；边界：必填。
	PackageKey string `json:"packageKey"`
	// Action 职责：冲突动作；使用：ContinueRemotePackageInstall；边界：overwrite/skip/fail。
	Action string `json:"action"`
}

// packageKeyArgs 职责：仅含 packageKey 的参数；使用：取消与卸载工具；边界：必填。
type packageKeyArgs struct {
	// PackageKey 职责：安装包 key；使用：定位安装或已安装包；边界：必填。
	PackageKey string `json:"packageKey"`
}

// itemIDArgs 职责：仅含 itemId 的参数；使用：资源库 Mod 启停；边界：必填。
type itemIDArgs struct {
	// ItemID 职责：资源库 Mod 条目 ID；使用：EnableMod/DisableMod；边界：必须来自资源库列表。
	ItemID string `json:"itemId"`
}

// environmentModArgs 职责：资源库 Mod 查询参数；使用：list_environment_mods；边界：query 可为空。
type environmentModArgs struct {
	// Query 职责：名称过滤关键词；使用：ListMods；边界：可为空。
	Query string `json:"query"`
}

// emptyArgs 职责：无参数工具参数；使用：开服启停与取消；边界：无字段。
type emptyArgs struct{}

// modToolSpecs 返回 Mod 域与开服工具规格。
// 使用：allToolSpecs 汇总；边界：写入工具在对应权限域关闭时不注册。
func (s *AgentService) modToolSpecs() []toolSpec {
	empty := agentToolkit.Schema(map[string]any{})
	packageKeySchema := agentToolkit.Schema(map[string]any{
		"packageKey": map[string]any{"type": "string", "minLength": 1, "maxLength": 300},
	}, "packageKey")
	return []toolSpec{
		s.readOnlySpec("search_mods", "搜索 Thunderstore Mod，返回分页摘要", agentToolkit.Schema(map[string]any{
			"keyword":  map[string]any{"type": "string", "minLength": 1, "maxLength": 100},
			"page":     map[string]any{"type": "integer", "minimum": 1, "default": 1},
			"pageSize": map[string]any{"type": "integer", "minimum": 1, "maximum": 20, "default": 10},
		}, "keyword"), s.toolSearchMods),
		s.readOnlySpec("list_installed_mods", "查询已安装 Mod 列表（最多 100 条）", empty, s.toolListInstalledMods),
		s.readOnlySpec("list_install_progress", "查询安装进度与冲突快照", empty, s.toolListInstallProgress),
		s.readOnlySpec("check_mod_updates", "检查已安装 Thunderstore Mod 的可用更新", empty, s.toolCheckModUpdates),
		s.readOnlySpec("list_environment_mods", "查询本地资源库 Mod 条目及其 itemId 与启用状态", agentToolkit.Schema(map[string]any{
			"query": map[string]any{"type": "string", "maxLength": 100},
		}), s.toolListEnvironmentMods),
		s.writeSpec("install_mod", "从 Thunderstore 解析并安装指定 Mod，支持取消", agentConstant.DomainMod, false, agentToolkit.Schema(map[string]any{
			"namespace": map[string]any{"type": "string", "minLength": 1, "maxLength": 100},
			"name":      map[string]any{"type": "string", "minLength": 1, "maxLength": 200},
			"version":   map[string]any{"type": "string", "maxLength": 64},
		}, "namespace", "name"), s.toolInstallMod),
		s.writeSpec("continue_install", "继续处理安装冲突（overwrite 覆盖 / skip 跳过 / fail 失败）", agentConstant.DomainMod, true, agentToolkit.Schema(map[string]any{
			"packageKey": map[string]any{"type": "string", "minLength": 1, "maxLength": 300},
			"action":     map[string]any{"type": "string", "enum": []string{"overwrite", "skip", "fail"}},
		}, "packageKey", "action"), s.toolContinueInstall),
		s.writeSpec("cancel_install", "取消指定 packageKey 的安装", agentConstant.DomainMod, false, packageKeySchema, s.toolCancelInstall),
		s.writeSpec("update_mod", "将已安装的 Thunderstore Mod 更新到最新可用版本", agentConstant.DomainMod, true, packageKeySchema, s.toolUpdateMod),
		s.writeSpec("uninstall_mod", "卸载已安装的 Mod", agentConstant.DomainMod, true, packageKeySchema, s.toolUninstallMod),
		s.writeSpec("enable_mod", "启用本地资源库中的 Mod 并同步到游戏目录", agentConstant.DomainMod, false, agentToolkit.Schema(map[string]any{
			"itemId": map[string]any{"type": "string", "minLength": 1, "maxLength": 200},
		}, "itemId"), s.toolEnableMod),
		s.writeSpec("disable_mod", "禁用本地资源库中的 Mod", agentConstant.DomainMod, false, agentToolkit.Schema(map[string]any{
			"itemId": map[string]any{"type": "string", "minLength": 1, "maxLength": 200},
		}, "itemId"), s.toolDisableMod),
		s.writeSpec("start_headless", "启动 Nebula 无头服务器，前置条件不满足时返回现有错误", agentConstant.DomainMod, false, empty, s.toolStartHeadless),
		s.writeSpec("stop_headless", "停止 Nebula 无头服务器", agentConstant.DomainMod, true, empty, s.toolStopHeadless),
	}
}

// toolSearchMods 搜索 Thunderstore Mod。
// 使用：search_mods；边界：固定 thunderstore 来源，描述截断到 200 字。
func (s *AgentService) toolSearchMods(ctx context.Context, args json.RawMessage) (any, error) {
	var input searchModsArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	keyword := strings.TrimSpace(input.Keyword)
	if keyword == "" || len([]rune(keyword)) > 100 {
		return nil, errors.New("keyword 不能为空且不超过 100 字符")
	}
	if input.Page == 0 {
		input.Page = 1
	}
	if input.PageSize == 0 {
		input.PageSize = 10
	}
	if input.Page < 1 {
		return nil, errors.New("page 必须大于等于 1")
	}
	if input.PageSize < 1 || input.PageSize > 20 {
		return nil, errors.New("pageSize 必须在 1 到 20 之间")
	}
	if s.Deps.Marketplace == nil {
		return nil, errors.New("市场服务不可用")
	}
	data, err := s.Deps.Marketplace.GetRemotePackageList("thunderstore", input.Page, input.PageSize, keyword)
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(data.List))
	for _, item := range data.List {
		items = append(items, map[string]any{
			"namespace":     item.Namespace,
			"name":          item.Name,
			"displayName":   item.DisplayName,
			"version":       item.Version,
			"description":   agentToolkit.Shorten(item.Description, 200),
			"downloadCount": item.DownloadCount,
		})
	}
	return map[string]any{
		"items": items, "total": data.Total, "page": data.Page, "pageSize": data.PageSize,
		"truncated": data.Total > data.Page*data.PageSize,
	}, nil
}

// toolListInstalledMods 返回已安装 Mod 摘要。
// 使用：list_installed_mods；边界：最多 100 条。
func (s *AgentService) toolListInstalledMods(ctx context.Context, args json.RawMessage) (any, error) {
	if err := agentToolkit.Decode(args, &emptyArgs{}); err != nil {
		return nil, err
	}
	if s.Deps.Installer == nil {
		return nil, errors.New("安装服务不可用")
	}
	installed, err := s.Deps.Installer.ListInstalledPackages()
	if err != nil {
		return nil, err
	}
	const limit = 100
	items := make([]map[string]any, 0, min(len(installed), limit))
	for index, item := range installed {
		if index >= limit {
			break
		}
		items = append(items, map[string]any{
			"packageKey": item.PackageKey, "name": item.DisplayName, "version": item.Version, "source": item.Source,
		})
	}
	return map[string]any{"items": items, "total": len(installed), "truncated": len(installed) > limit}, nil
}

// toolListInstallProgress 返回安装进度快照。
// 使用：list_install_progress；边界：无快照时返回空列表。
func (s *AgentService) toolListInstallProgress(ctx context.Context, args json.RawMessage) (any, error) {
	if err := agentToolkit.Decode(args, &emptyArgs{}); err != nil {
		return nil, err
	}
	if s.Deps.Installer == nil {
		return nil, errors.New("安装服务不可用")
	}
	snapshots, err := s.Deps.Installer.ListInstallProgressSnapshots()
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(snapshots))
	for _, snapshot := range snapshots {
		entry := map[string]any{
			"packageKey": snapshot.PackageKey, "stage": snapshot.Stage, "status": snapshot.Status,
			"percent": snapshot.Percent, "message": snapshot.Message,
		}
		if snapshot.Conflict != nil {
			entry["hasConflict"] = true
		}
		items = append(items, entry)
	}
	return map[string]any{"items": items}, nil
}

// toolCheckModUpdates 检查已安装 Mod 更新。
// 使用：check_mod_updates；边界：只返回有更新的包摘要。
func (s *AgentService) toolCheckModUpdates(ctx context.Context, args json.RawMessage) (any, error) {
	if err := agentToolkit.Decode(args, &emptyArgs{}); err != nil {
		return nil, err
	}
	if s.Deps.Installer == nil {
		return nil, errors.New("安装服务不可用")
	}
	updates, err := s.Deps.Installer.CheckInstalledPackageUpdates(false)
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(updates))
	for _, update := range updates {
		items = append(items, map[string]any{
			"packageKey": update.PackageKey, "currentVersion": update.CurrentVersion,
			"latestVersion": update.LatestVersion, "targetPackageKey": update.LatestPackage.Key,
		})
	}
	return map[string]any{"items": items, "total": len(items)}, nil
}

// toolListEnvironmentMods 返回资源库 Mod 条目。
// 使用：list_environment_mods；边界：返回 itemId 供 enable_mod/disable_mod 使用，最多 100 条。
func (s *AgentService) toolListEnvironmentMods(ctx context.Context, args json.RawMessage) (any, error) {
	var input environmentModArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	if s.Deps.Environment == nil {
		return nil, errors.New("环境管理服务不可用")
	}
	mods, err := s.Deps.Environment.ListMods(strings.TrimSpace(input.Query))
	if err != nil {
		return nil, err
	}
	const limit = 100
	items := make([]map[string]any, 0, min(len(mods), limit))
	for index, item := range mods {
		if index >= limit {
			break
		}
		items = append(items, map[string]any{
			"itemId": item.ID, "name": item.Name, "version": item.Version, "state": item.State,
			"supported": item.Supported, "installerManaged": item.InstallerManaged,
		})
	}
	return map[string]any{"items": items, "total": len(mods), "truncated": len(mods) > limit}, nil
}

// toolInstallMod 解析并安装 Thunderstore Mod。
// 使用：install_mod；边界：ctx 取消时尝试调用 CancelRemotePackageInstall，已有安装器恢复逻辑不改。
func (s *AgentService) toolInstallMod(ctx context.Context, args json.RawMessage) (any, error) {
	if !s.allowDomain(agentConstant.DomainMod) {
		return nil, errors.New("Mod 写入工具未启用")
	}
	var input installModArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	namespace, name := strings.TrimSpace(input.Namespace), strings.TrimSpace(input.Name)
	if namespace == "" || name == "" {
		return nil, errors.New("namespace 与 name 不能为空")
	}
	if s.Deps.Marketplace == nil || s.Deps.Installer == nil {
		return nil, errors.New("Mod 市场或安装服务不可用")
	}
	pack, err := s.Deps.Marketplace.ResolveThunderstorePackage(namespace, name, strings.TrimSpace(input.Version))
	if err != nil {
		return nil, err
	}
	if pack == nil {
		return nil, errors.New("未解析到目标 Mod 包")
	}
	type outcome struct {
		result any
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		res, installErr := s.Deps.Installer.InstallRemotePackage(*pack)
		if installErr != nil {
			done <- outcome{err: installErr}
			return
		}
		done <- outcome{result: map[string]any{
			"packageKey": res.PackageKey, "packageName": res.PackageName, "installed": res.Installed,
			"skipped": res.Skipped, "message": res.Message,
		}}
	}()
	select {
	case result := <-done:
		if result.err != nil {
			return nil, result.err
		}
		return result.result, nil
	case <-ctx.Done():
		_ = s.Deps.Installer.CancelRemotePackageInstall(pack.Key)
		return nil, errors.New("安装已取消")
	}
}

// toolContinueInstall 处理安装冲突。
// 使用：continue_install；边界：action 非法直接拒绝。
func (s *AgentService) toolContinueInstall(ctx context.Context, args json.RawMessage) (any, error) {
	if !s.allowDomain(agentConstant.DomainMod) {
		return nil, errors.New("Mod 写入工具未启用")
	}
	var input continueInstallArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	packageKey := strings.TrimSpace(input.PackageKey)
	action := strings.ToLower(strings.TrimSpace(input.Action))
	if packageKey == "" {
		return nil, errors.New("packageKey 不能为空")
	}
	if action != "overwrite" && action != "skip" && action != "fail" {
		return nil, errors.New("action 只能是 overwrite、skip 或 fail")
	}
	if s.Deps.Installer == nil {
		return nil, errors.New("安装服务不可用")
	}
	result, err := s.Deps.Installer.ContinueRemotePackageInstall(packageKey, action)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"packageKey": result.PackageKey, "installed": result.Installed, "skipped": result.Skipped, "message": result.Message,
	}, nil
}

// toolCancelInstall 取消安装。
// 使用：cancel_install；边界：取消失败返回明确错误。
func (s *AgentService) toolCancelInstall(ctx context.Context, args json.RawMessage) (any, error) {
	if !s.allowDomain(agentConstant.DomainMod) {
		return nil, errors.New("Mod 写入工具未启用")
	}
	var input packageKeyArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	packageKey := strings.TrimSpace(input.PackageKey)
	if packageKey == "" {
		return nil, errors.New("packageKey 不能为空")
	}
	if s.Deps.Installer == nil {
		return nil, errors.New("安装服务不可用")
	}
	if err := s.Deps.Installer.CancelRemotePackageInstall(packageKey); err != nil {
		return nil, err
	}
	return map[string]any{"packageKey": packageKey, "canceled": true, "message": "已请求取消安装"}, nil
}

// toolUpdateMod 更新已安装 Mod 到最新可用版本。
// 使用：update_mod；边界：无可用更新时返回明确错误；更新目标由检查结果决定。
func (s *AgentService) toolUpdateMod(ctx context.Context, args json.RawMessage) (any, error) {
	if !s.allowDomain(agentConstant.DomainMod) {
		return nil, errors.New("Mod 写入工具未启用")
	}
	var input packageKeyArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	packageKey := strings.TrimSpace(input.PackageKey)
	if packageKey == "" {
		return nil, errors.New("packageKey 不能为空")
	}
	if s.Deps.Installer == nil {
		return nil, errors.New("安装服务不可用")
	}
	updates, err := s.Deps.Installer.CheckInstalledPackageUpdates(false)
	if err != nil {
		return nil, err
	}
	targetKey := ""
	for _, update := range updates {
		if update.PackageKey == packageKey {
			targetKey = update.LatestPackage.Key
			break
		}
	}
	if targetKey == "" {
		return nil, errors.New("未找到该 Mod 的可用更新")
	}
	type outcome struct {
		result any
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		res, updateErr := s.Deps.Installer.UpdateRemotePackage(packageKey, targetKey)
		if updateErr != nil {
			done <- outcome{err: updateErr}
			return
		}
		done <- outcome{result: map[string]any{
			"packageKey": res.PackageKey, "targetPackageKey": targetKey, "packageName": res.PackageName,
			"installed": res.Installed, "message": res.Message,
		}}
	}()
	select {
	case result := <-done:
		if result.err != nil {
			return nil, result.err
		}
		return result.result, nil
	case <-ctx.Done():
		_ = s.Deps.Installer.CancelRemotePackageInstall(targetKey)
		return nil, errors.New("更新已取消")
	}
}

// toolUninstallMod 卸载已安装 Mod。
// 使用：uninstall_mod；边界：共享依赖占用等错误原样返回。
func (s *AgentService) toolUninstallMod(ctx context.Context, args json.RawMessage) (any, error) {
	if !s.allowDomain(agentConstant.DomainMod) {
		return nil, errors.New("Mod 写入工具未启用")
	}
	var input packageKeyArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	packageKey := strings.TrimSpace(input.PackageKey)
	if packageKey == "" {
		return nil, errors.New("packageKey 不能为空")
	}
	if s.Deps.Installer == nil {
		return nil, errors.New("安装服务不可用")
	}
	result, err := s.Deps.Installer.UninstallRemotePackage(packageKey)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"packageKey": result.PackageKey, "uninstalled": result.Uninstalled, "message": result.Message,
	}, nil
}

// toolEnableMod 启用资源库 Mod。
// 使用：enable_mod；边界：itemId 必须来自 list_environment_mods。
func (s *AgentService) toolEnableMod(ctx context.Context, args json.RawMessage) (any, error) {
	return s.setEnvironmentModEnabled(args, true)
}

// toolDisableMod 禁用资源库 Mod。
// 使用：disable_mod；边界：itemId 必须来自 list_environment_mods。
func (s *AgentService) toolDisableMod(ctx context.Context, args json.RawMessage) (any, error) {
	return s.setEnvironmentModEnabled(args, false)
}

// setEnvironmentModEnabled 统一处理资源库 Mod 启停。
// 使用：enable_mod/disable_mod；边界：再次校验权限，返回操作消息与最新 Mod 状态。
func (s *AgentService) setEnvironmentModEnabled(args json.RawMessage, enabled bool) (any, error) {
	if !s.allowDomain(agentConstant.DomainMod) {
		return nil, errors.New("Mod 写入工具未启用")
	}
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
	var result environment.EnvironmentOperationResult
	var err error
	if enabled {
		result, err = s.Deps.Environment.EnableMod(itemID)
	} else {
		result, err = s.Deps.Environment.DisableMod(itemID)
	}
	if err != nil {
		return nil, err
	}
	payload := map[string]any{
		"itemId": itemID, "enabled": enabled,
		"message": result.Message, "operationId": result.OperationID,
	}
	if result.Mod != nil {
		payload["mod"] = map[string]any{
			"itemId": result.Mod.ID, "name": result.Mod.Name, "version": result.Mod.Version,
			"state": result.Mod.State, "supported": result.Mod.Supported, "installerManaged": result.Mod.InstallerManaged,
		}
	}
	return payload, nil
}

// toolStartHeadless 启动无头服务器。
// 使用：start_headless；边界：前置条件不满足时返回现有服务错误，不伪造成功。
func (s *AgentService) toolStartHeadless(ctx context.Context, args json.RawMessage) (any, error) {
	if !s.allowDomain(agentConstant.DomainMod) {
		return nil, errors.New("Mod 写入工具未启用")
	}
	if err := agentToolkit.Decode(args, &emptyArgs{}); err != nil {
		return nil, err
	}
	if s.Deps.Headless == nil {
		return nil, errors.New("开服服务不可用")
	}
	result, err := s.Deps.Headless.StartEnvironment()
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"started": result.Started, "skipped": result.Skipped, "processId": result.ProcessID, "message": result.Message,
	}, nil
}

// toolStopHeadless 停止无头服务器。
// 使用：stop_headless；边界：未运行或停止失败返回现有服务错误。
func (s *AgentService) toolStopHeadless(ctx context.Context, args json.RawMessage) (any, error) {
	if !s.allowDomain(agentConstant.DomainMod) {
		return nil, errors.New("Mod 写入工具未启用")
	}
	if err := agentToolkit.Decode(args, &emptyArgs{}); err != nil {
		return nil, err
	}
	if s.Deps.Headless == nil {
		return nil, errors.New("开服服务不可用")
	}
	result, err := s.Deps.Headless.StopEnvironment()
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"stopped": result.Stopped, "skipped": result.Skipped, "processId": result.ProcessID, "message": result.Message,
	}, nil
}
