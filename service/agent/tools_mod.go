package agent

// 文件职责：实现 Mod 市场、安装/更新/卸载、BepInEx 前置框架、资源库 Mod 启停与开服启停工具 Handler。
// 使用：工具注册表按 Mod 写入权限域注册；模型通过 MCP 完成插件与 BepInEx 增删改查及开服操作。
// 边界：不直接下载、解压或修改文件；安装事务、冲突恢复、BepInEx 与取消语义完全复用现有服务。

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	agentConstant "DysonSphereBox/constant/agent"
	agentToolkit "DysonSphereBox/helper/agent/toolkit"
	bepinexContract "DysonSphereBox/helper/modDependence/bepinex/contract"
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

// toolSearchMods 搜索 Thunderstore Mod。
// 使用：search_mods；边界：固定 thunderstore 来源，描述截断到 200 字。
// @mcp:tool
// @mcp:name search_mods
// @mcp:description 搜索 Thunderstore Mod，返回分页摘要
// @mcp:domain read
// @mcp:access read
// @mcp:schema schemaSearchMods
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
// @mcp:tool
// @mcp:name list_installed_mods
// @mcp:description 查询已安装 Mod 列表（最多 100 条）
// @mcp:domain read
// @mcp:access read
// @mcp:schema schemaEmpty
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
// @mcp:tool
// @mcp:name list_install_progress
// @mcp:description 查询安装进度与冲突快照
// @mcp:domain read
// @mcp:access read
// @mcp:schema schemaEmpty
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
// @mcp:tool
// @mcp:name check_mod_updates
// @mcp:description 检查已安装 Thunderstore Mod 的可用更新
// @mcp:domain read
// @mcp:access read
// @mcp:schema schemaEmpty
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
// @mcp:tool
// @mcp:name list_environment_mods
// @mcp:description 查询本地资源库 Mod 条目及其 itemId 与启用状态
// @mcp:domain read
// @mcp:access read
// @mcp:schema schemaQuery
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
// @mcp:tool
// @mcp:name install_mod
// @mcp:description 从 Thunderstore 解析并安装指定 Mod，支持取消
// @mcp:domain mod
// @mcp:access write
// @mcp:destructive false
// @mcp:schema schemaInstallMod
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
// @mcp:tool
// @mcp:name continue_install
// @mcp:description 继续处理安装冲突（overwrite 覆盖 / skip 跳过 / fail 失败）
// @mcp:domain mod
// @mcp:access write
// @mcp:destructive true
// @mcp:schema schemaContinueInstall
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
// @mcp:tool
// @mcp:name cancel_install
// @mcp:description 取消指定 packageKey 的安装
// @mcp:domain mod
// @mcp:access write
// @mcp:destructive false
// @mcp:schema schemaPackageKey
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
// @mcp:tool
// @mcp:name update_mod
// @mcp:description 将已安装的 Thunderstore Mod 更新到最新可用版本
// @mcp:domain mod
// @mcp:access write
// @mcp:destructive true
// @mcp:schema schemaPackageKey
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
// @mcp:tool
// @mcp:name uninstall_mod
// @mcp:description 卸载已安装的 Mod
// @mcp:domain mod
// @mcp:access write
// @mcp:destructive true
// @mcp:schema schemaPackageKey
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
// @mcp:tool
// @mcp:name enable_mod
// @mcp:description 启用本地资源库中的 Mod 并同步到游戏目录
// @mcp:domain mod
// @mcp:access write
// @mcp:destructive false
// @mcp:schema schemaItemID
func (s *AgentService) toolEnableMod(ctx context.Context, args json.RawMessage) (any, error) {
	return s.setEnvironmentModEnabled(args, true)
}

// toolDisableMod 禁用资源库 Mod。
// 使用：disable_mod；边界：itemId 必须来自 list_environment_mods。
// @mcp:tool
// @mcp:name disable_mod
// @mcp:description 禁用本地资源库中的 Mod
// @mcp:domain mod
// @mcp:access write
// @mcp:destructive false
// @mcp:schema schemaItemID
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
// @mcp:tool
// @mcp:name start_headless
// @mcp:description 启动 Nebula 无头服务器，前置条件不满足时返回现有错误
// @mcp:domain mod
// @mcp:access write
// @mcp:destructive false
// @mcp:schema schemaEmpty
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
// @mcp:tool
// @mcp:name stop_headless
// @mcp:description 停止 Nebula 无头服务器
// @mcp:domain mod
// @mcp:access write
// @mcp:destructive true
// @mcp:schema schemaEmpty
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

// toolDeleteMod 删除本地资源库指定 Mod。
// 使用：delete_mod；边界：已启用 Mod 会先禁用并清理同步文件，删除后不可恢复。
// @mcp:tool
// @mcp:name delete_mod
// @mcp:description 删除本地资源库中的指定 Mod；已启用时先安全禁用并移除同步文件，删除后不可恢复
// @mcp:domain mod
// @mcp:access write
// @mcp:destructive true
// @mcp:schema schemaItemID
func (s *AgentService) toolDeleteMod(ctx context.Context, args json.RawMessage) (any, error) {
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
	result, err := s.Deps.Environment.DeleteMod(itemID)
	if err != nil {
		return nil, err
	}
	return s.environmentOperationSummary(result), nil
}

// toolGetBepInExStatus 返回当前游戏目录 BepInEx 前置框架状态。
// 使用：get_bepinex_status；边界：只读检测，不执行安装、修复或卸载。
// @mcp:tool
// @mcp:name get_bepinex_status
// @mcp:description 查询当前游戏目录 BepInEx 前置框架的安装状态、版本与缺失文件；只读，不执行安装修复
// @mcp:domain read
// @mcp:access read
// @mcp:schema schemaEmpty
func (s *AgentService) toolGetBepInExStatus(ctx context.Context, args json.RawMessage) (any, error) {
	if err := agentToolkit.Decode(args, &emptyArgs{}); err != nil {
		return nil, err
	}
	if s.Deps.BepInEx == nil {
		return nil, errors.New("BepInEx 服务不可用")
	}
	status, err := s.Deps.BepInEx.GetStatus()
	if err != nil {
		return nil, err
	}
	if status == nil {
		return nil, errors.New("未获取到 BepInEx 状态")
	}
	return s.summarizeBepInExStatus(*status), nil
}

// toolInstallBepInEx 安装 BepInEx 前置框架。
// 使用：install_bepinex；边界：受 Mod 写入权限与全局操作锁保护，失败原样返回服务错误。
// @mcp:tool
// @mcp:name install_bepinex
// @mcp:description 安装 BepInEx 前置框架到当前游戏目录；已满足时跳过或修复，不卸载已安装 Mod
// @mcp:domain mod
// @mcp:access write
// @mcp:destructive false
// @mcp:schema schemaEmpty
func (s *AgentService) toolInstallBepInEx(ctx context.Context, args json.RawMessage) (any, error) {
	if !s.allowDomain(agentConstant.DomainMod) {
		return nil, errors.New("Mod 写入工具未启用")
	}
	if err := agentToolkit.Decode(args, &emptyArgs{}); err != nil {
		return nil, err
	}
	if s.Deps.BepInEx == nil {
		return nil, errors.New("BepInEx 服务不可用")
	}
	result, err := s.Deps.BepInEx.Install()
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, errors.New("未获取到 BepInEx 安装结果")
	}
	payload := map[string]any{
		"installed": result.Installed, "skipped": result.Skipped, "message": result.Message,
		"status": s.summarizeBepInExStatus(result.Status),
	}
	if result.Package != nil {
		payload["package"] = map[string]any{
			"fullName": result.Package.FullName, "owner": result.Package.Owner,
			"name": result.Package.Name, "version": result.Package.Version,
		}
	}
	return payload, nil
}

// toolUpdateBepInEx 更新或补装 BepInEx 前置框架。
// 使用：update_bepinex；边界：当前已安装时由服务跳过重复写入，不删除已安装 Mod。
// @mcp:tool
// @mcp:name update_bepinex
// @mcp:description 更新或补装 BepInEx 前置框架；当前已安装时跳过，不删除已安装 Mod
// @mcp:domain mod
// @mcp:access write
// @mcp:destructive true
// @mcp:schema schemaEmpty
func (s *AgentService) toolUpdateBepInEx(ctx context.Context, args json.RawMessage) (any, error) {
	if !s.allowDomain(agentConstant.DomainMod) {
		return nil, errors.New("Mod 写入工具未启用")
	}
	if err := agentToolkit.Decode(args, &emptyArgs{}); err != nil {
		return nil, err
	}
	if s.Deps.BepInEx == nil {
		return nil, errors.New("BepInEx 服务不可用")
	}
	result, err := s.Deps.BepInEx.Update()
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, errors.New("未获取到 BepInEx 更新结果")
	}
	payload := map[string]any{
		"installed": result.Installed, "skipped": result.Skipped, "message": result.Message,
		"status": s.summarizeBepInExStatus(result.Status),
	}
	if result.Package != nil {
		payload["package"] = map[string]any{
			"fullName": result.Package.FullName, "owner": result.Package.Owner,
			"name": result.Package.Name, "version": result.Package.Version,
		}
	}
	return payload, nil
}

// toolUninstallBepInEx 卸载 BepInEx 前置框架。
// 使用：uninstall_bepinex；边界：只返回删除数量与状态摘要，不返回具体文件路径。
// @mcp:tool
// @mcp:name uninstall_bepinex
// @mcp:description 卸载当前游戏目录中的 BepInEx 前置框架并清理对应安装与同步记录；不会删除游戏本体
// @mcp:domain mod
// @mcp:access write
// @mcp:destructive true
// @mcp:schema schemaEmpty
func (s *AgentService) toolUninstallBepInEx(ctx context.Context, args json.RawMessage) (any, error) {
	if !s.allowDomain(agentConstant.DomainMod) {
		return nil, errors.New("Mod 写入工具未启用")
	}
	if err := agentToolkit.Decode(args, &emptyArgs{}); err != nil {
		return nil, err
	}
	if s.Deps.BepInEx == nil {
		return nil, errors.New("BepInEx 服务不可用")
	}
	result, err := s.Deps.BepInEx.Uninstall()
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, errors.New("未获取到 BepInEx 卸载结果")
	}
	return map[string]any{
		"removed": result.Removed, "skipped": result.Skipped, "message": result.Message,
		"removedCount": len(result.RemovedPaths), "status": s.summarizeBepInExStatus(result.Status),
	}, nil
}

// summarizeBepInExStatus 职责：裁剪 BepInEx 状态并省略绝对路径。
// 使用：get_bepinex_status 与 BepInEx 安装/更新/卸载结果；边界：缺失文件最多返回 20 条。
func (s *AgentService) summarizeBepInExStatus(status bepinexContract.BepInExStatus) map[string]any {
	const missingLimit = 20
	missing := make([]string, 0, min(len(status.MissingFiles), missingLimit))
	for index, file := range status.MissingFiles {
		if index >= missingLimit {
			break
		}
		missing = append(missing, file)
	}
	return map[string]any{
		"installed":             status.Installed,
		"installedVersion":      status.InstalledVersion,
		"missingFiles":          missing,
		"missingFilesTruncated": len(status.MissingFiles) > missingLimit,
		"coreExists":            status.CoreExists,
		"preloaderExists":       status.PreloaderExists,
		"winHTTPExists":         status.WinHTTPExists,
		"doorstopExists":        status.DoorstopExists,
		"doorstopValid":         status.DoorstopValid,
	}
}
