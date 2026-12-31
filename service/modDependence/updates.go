package modDependence

// 文件职责：提供已安装市场包的更新检查与更新安装入口。
// 使用：模组市场通过 InstallerService 检查更新，再以旧包和目标包 key 发起更新。
// 边界：只编排查询、校验和现有安装服务；不直接下载、修改文件或改变冲突策略。

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"DysonSphereBox/helper/modDependence/engine/registry"
	"DysonSphereBox/helper/modDependence/engine/task"
	"DysonSphereBox/helper/modDependence/installer/contract"
	"DysonSphereBox/helper/modDependence/marketplace/thunderstoreindex"
	"DysonSphereBox/helper/modDependence/updates"
)

// CheckInstalledPackageUpdates 检查本地已安装 Thunderstore 包的可用更新。
// 职责：先读取并筛选安装摘要，再加载一次全量索引，由纯查询 helper 构造更新列表。
// 使用：模组市场加载或刷新更新状态时调用，forceRefresh 决定是否绕过现有索引缓存。
// 边界：身份缺失、废弃、框架或版本无法确认递增的包不返回更新；无候选时不请求远端，不执行安装。
// 逻辑流：1. 查询已安装摘要 => 2. 筛选 Thunderstore 完整身份 => 3. 单次加载索引 => 4. 构造严格递增的更新列表。
func (service *InstallerService) CheckInstalledPackageUpdates(forceRefresh bool) ([]updates.PackageUpdate, error) {
	installed, err := registry.ListInstalledPackageSummaries()
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(installed, updates.IsUpdateCandidate) {
		return []updates.PackageUpdate{}, nil
	}

	index, err := thunderstoreindex.LoadIndex(context.Background(), !forceRefresh)
	if err != nil {
		return nil, err
	}
	return updates.BuildUpdates(installed, index), nil
}

// UpdateRemotePackage 将仍已安装的 Thunderstore 包更新到指定的更高 active 版本。
// 职责：提前注册目标 key 的取消句柄后再解析远端目标，在安装事务内核对旧入口已被迁移。
// 使用：模组市场或资源页以 PackageUpdate.PackageKey 和 LatestPackage.Key 发起单包更新。
// 边界：拒绝跨来源、跨身份、等版本和降级；解析与安装全阶段均支持通过 targetPackageKey 取消，取消和冲突不记录为普通失败审计。
// 逻辑流：1. 校验 key => 2. 持锁并提前注册取消句柄 => 3. 解析并校验更新目标 => 4. 强制准备主包 => 5. 原子确认版本替换。
// @MCP:tool
// @MCP:name update_mod
// @MCP:group mod
// @MCP:description 将已安装的 Thunderstore Mod 更新到最新可用版本
// @MCP:displayName 更新模组
// @MCP:prompt 适用场景：当用户需要「更新模组」相关能力时使用。
// @MCP:prompt 使用规则：执行前确认目标对象与影响范围，明确不可恢复风险；严格按真实执行回执反馈，失败时说明原因，未获成功回执不得宣称完成。
// @MCP:domain mod
// @MCP:access write
// @MCP:destructive true
// @MCP:handler toolUpdateMod
// @MCP:param packageKey {"maxLength":300,"minLength":1,"type":"string"}
// @MCP:required packageKey
func (service *InstallerService) UpdateRemotePackage(packageKey string, targetPackageKey string) (*contract.PackageInstallResult, error) {
	packageKey = strings.TrimSpace(packageKey)
	targetPackageKey = strings.TrimSpace(targetPackageKey)
	if packageKey == "" || targetPackageKey == "" {
		return nil, fmt.Errorf("已安装包 key 和更新目标 key 不能为空")
	}
	return service.runInstall(targetPackageKey, task.Intent{PreviousKey: packageKey, ForceRootReinstall: true}, "")
}
