package updates

// 文件职责：提供更新目标的只读查询与身份、版本校验。
// 使用：InstallerService 更新和继续更新冲突时解析可信远端 DTO。
// 边界：复用安装摘要查询和 Thunderstore 索引缓存；不安装、不迁移入口、不修改用户模组或决定审计。

import (
	"context"
	"fmt"
	"strings"

	modDependenceResponse "DysonSphereBox/apiDefinition/modDependence"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/engine/registry"
	"DysonSphereBox/helper/modDependence/engine/resolve"
	"DysonSphereBox/helper/modDependence/installer/contract"
	"DysonSphereBox/helper/modDependence/marketplace/thunderstoreindex"
	"DysonSphereBox/helper/modDependence/marketplace/thunderstoremeta"
	"DysonSphereBox/helper/modDependence/marketplace/thunderstoreview"
)

// ResolvedUpdate 职责：传递已校验的目标和本次读取的目录；使用：更新执行与依赖修复；边界：目录仅用于本次顺序操作。
type ResolvedUpdate struct {
	// Pack 职责：保存已通过更新资格核验的包；使用：建立安装意图；边界：调用方继续校验文件及归属。
	Pack modDependenceResponse.RemoteModPackageDTO
	// Catalog 职责：共享同一份目录快照；使用：依赖解析和补装；边界：不再次读取网络或缓存。
	Catalog resolve.Catalog
}

// ResolveUpdateWithContext 在可取消上下文中重新查询已安装入口并解析同身份的更高 active 版本。
// 职责：校验旧包仍已安装且来源为 Thunderstore，加载索引时响应取消信号，并验证目标 key 身份、可用状态和语义版本递增。
// 使用：更新服务在持有安装取消句柄后调用，确保在索引加载阶段即可取消更新。
// 边界：取消时统一返回 fileops.ErrInstallCancelled；拒绝废弃、框架、inactive、跨身份、等版本和降级目标。
// 逻辑流：1. 检查取消并读取当前安装摘要 => 2. 校验旧入口与目标身份 => 3. 带上下文加载可复用索引 => 4. 匹配并校验 active 版本 => 5. 转换可信 DTO。
func ResolveUpdateWithContext(ctx context.Context, installedKey string, targetKey string) (*ResolvedUpdate, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := domain.Check(ctx); err != nil {
		return nil, err
	}
	installedKey = strings.TrimSpace(installedKey)
	targetKey = strings.TrimSpace(targetKey)
	if installedKey == "" || targetKey == "" {
		return nil, fmt.Errorf("已安装包 key 和更新目标 key 不能为空")
	}
	installed, err := registry.ListInstalledPackageSummaries()
	if err != nil {
		return nil, err
	}
	var local *contract.InstalledPackageSummary
	for i := range installed {
		if installed[i].PackageKey == installedKey {
			local = &installed[i]
			break
		}
	}
	if local == nil {
		return nil, fmt.Errorf("原包已不处于已安装状态：%s", installedKey)
	}
	if local.BackedUp {
		return nil, fmt.Errorf("该市场模组已备份，请先禁用当前本机版本")
	}
	identity, eligible := installedIdentity(*local)
	if !eligible {
		return nil, fmt.Errorf("仅支持更新身份完整的已安装 Thunderstore 包：%s", installedKey)
	}
	target, valid := domain.ParseThunderstoreKey(targetKey)
	if !valid {
		return nil, fmt.Errorf("无效的 Thunderstore 更新目标 key：%s", targetKey)
	}
	if !domain.SamePackage(installedKey, targetKey) {
		return nil, fmt.Errorf("更新目标与已安装包的命名空间或名称不一致：%s", targetKey)
	}
	floor := installedVersions(installed)[identity.Identity()]
	if floor.blocked {
		return nil, fmt.Errorf("同一模组仍有暂停或版本无法核验的安装记录，请先处理旧记录：%s", installedKey)
	}
	targetVersion := target.Version
	if !floor.accepts(targetVersion) {
		if thunderstoremeta.IsNewerVersion(floor.componentVersion, targetVersion) {
			return nil, fmt.Errorf("更新目标 %s 低于仍被引用的组件版本 %s", targetVersion, floor.componentVersion)
		}
		return nil, fmt.Errorf("更新目标语义版本必须严格高于所有当前入口版本：%s → %s", floor.rootVersion, targetVersion)
	}

	index, err := thunderstoreindex.LoadIndex(ctx, true)
	if err != nil {
		if cancelled := domain.Check(ctx); cancelled != nil {
			return nil, cancelled
		}
		return nil, err
	}
	if err := domain.Check(ctx); err != nil {
		return nil, err
	}
	pkg, version, ok := index.Exact(targetKey)
	if !ok || thunderstoreview.PackageKey(pkg, version) != targetKey {
		return nil, fmt.Errorf("Thunderstore 更新目标不存在：%s", targetKey)
	}
	if !eligiblePackage(pkg) {
		return nil, fmt.Errorf("更新目标已废弃或属于框架工具包：%s", targetKey)
	}
	if !version.IsActive {
		return nil, fmt.Errorf("更新目标版本已不可用：%s", targetKey)
	}
	return &ResolvedUpdate{Pack: index.Remote(pkg, version), Catalog: updateCatalog{index: index}}, nil
}

// updateCatalog 职责：把更新资格检查已加载的索引交给组件解析；使用：同一次更新的解析及修复；边界：精确查询允许历史版本，主包资格已单独核验。
type updateCatalog struct {
	index *thunderstoreview.Index
}

// Exact 职责：从更新快照查询指定版本；使用：锁定依赖及原版本修复；边界：调用方按预期用途验证所选版本。
func (catalog updateCatalog) Exact(ctx context.Context, key string) (*modDependenceResponse.RemoteModPackageDTO, error) {
	if err := domain.Check(ctx); err != nil {
		return nil, err
	}
	pack, version, found := catalog.index.Exact(key)
	if !found {
		return nil, fmt.Errorf("找不到 Thunderstore 版本：%q", key)
	}
	result := catalog.index.Remote(pack, version)
	return &result, nil
}

// Latest 职责：从更新快照查找最新可用版本；使用：非锁定依赖的版本选择；边界：不改变当前快照。
func (catalog updateCatalog) Latest(ctx context.Context, namespace, name string) (*modDependenceResponse.RemoteModPackageDTO, error) {
	if err := domain.Check(ctx); err != nil {
		return nil, err
	}
	pack, version, found := catalog.index.Latest(namespace, name)
	if !found {
		return nil, fmt.Errorf("Thunderstore 包没有可用版本：%s-%s", namespace, name)
	}
	result := catalog.index.Remote(pack, version)
	return &result, nil
}
