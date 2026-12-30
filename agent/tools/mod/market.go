package mod

// 文件职责：处理市场搜索与已安装包查询。使用：从盒子注册表接收业务实例。边界：保留来源与真实包键，不访问下载或安装目录。

import (
	"context"
	"errors"

	"DysonSphereBox/agent/toolkit"
	contract "DysonSphereBox/helper/modDependence/installer/contract"
	"DysonSphereBox/service/environment"
	svc "DysonSphereBox/service/modDependence"
)

// Tools 职责：组合 Mod 管理、安装、无头服和本地资源依赖。使用：各工厂仅捕获所需能力。边界：不绕过原业务服务。
type Tools struct {
	Marketplace *svc.MarketplaceService                // Marketplace 解析和检索市场包，不接管安装事务。
	Installer   *svc.InstallerService                  // Installer 提交、取消或查回原安装器的事务。
	Headless    *svc.HeadlessService                   // Headless 使用既有无头服配置和进程管理。
	BepInEx     *svc.BepInExService                    // BepInEx 通过框架服务校验及维护安装状态。
	Environment *environment.EnvironmentManagerService // Environment 使用已注册的资源库服务处理条目和操作记录。
	Write       func() error                           // Write 每次写入前复核所属权限域，缺席时拒绝。
}

// mutation 职责：先复核授权再解析写入参数。使用：业务校验完成后核对服务。边界：未配置授权时拒绝操作。
func (s Tools) mutation(ok bool, message string) toolkit.AdaptOptions {
	return toolkit.AdaptOptions{BeforeDecode: toolkit.Authorized(s.Write), Ready: toolkit.Require(ok, message)}
}

// searchModsArgs 职责：search_mods 参数；使用：Thunderstore 搜索；边界：pageSize 1～20。
type searchModsArgs struct {
	// Keyword 职责：搜索关键词；使用：远端查询；边界：必填，最长 100 字符。
	Keyword string `json:"keyword"`
	// Page 职责：页码；使用：分页；边界：默认 1。
	Page int `json:"page"`
	// PageSize 职责：每页条数；使用：分页；边界：1～20，默认 10。
	PageSize int `json:"pageSize"`
}

// ToolSearchMods 职责：查询 Thunderstore。使用：归一化关键词与分页。边界：每页最多 20 项，说明截取前 200 字。
func (s Tools) ToolSearchMods() toolkit.Handler {
	return toolkit.Adapt(toolkit.AdaptOptions{Ready: toolkit.Require(s.Marketplace != nil, "市场服务不可用")}, func(in *searchModsArgs) (err error) {
		if in.Keyword, err = toolkit.TrimText(in.Keyword, "keyword", true, 100); err != nil {
			return errors.New("keyword 不能为空且不超过 100 字符")
		}
		if in.Page < 0 {
			return errors.New("page 必须大于等于 1")
		}
		in.Page, in.PageSize, err = toolkit.NormalizePage(in.Page, in.PageSize, 10, 20)
		return
	}, func(_ context.Context, input searchModsArgs) (map[string]any, error) {
		data, err := s.Marketplace.GetRemotePackageList("thunderstore", input.Page, input.PageSize, input.Keyword)
		if err != nil {
			return nil, err
		}
		items := make([]map[string]any, 0, len(data.List))
		for _, item := range data.List {
			items = append(items, map[string]any{
				"namespace": item.Namespace, "name": item.Name,
				"displayName": item.DisplayName, "version": item.Version,
				"description":   toolkit.Shorten(item.Description, 200),
				"downloadCount": item.DownloadCount,
			})
		}
		return map[string]any{
			"items": items, "total": data.Total, "page": data.Page, "pageSize": data.PageSize,
			"truncated": data.Total > data.Page*data.PageSize,
		}, nil
	}, nil)
}

// ToolListInstalledMods 职责：读取已安装包登记。使用：取得带来源的包键。边界：最多 100 项。
func (s Tools) ToolListInstalledMods() toolkit.Handler {
	return toolkit.AdaptEmpty(toolkit.AdaptOptions{Guard: toolkit.Require(s.Installer != nil, "安装服务不可用")},
		func(context.Context) ([]contract.InstalledPackageSummary, error) {
			return s.Installer.ListInstalledPackages()
		},
		func(installed []contract.InstalledPackageSummary) any {
			items, cut := toolkit.ClipSlice(installed, 100, func(item contract.InstalledPackageSummary) map[string]any {
				return map[string]any{"packageKey": item.PackageKey, "name": item.DisplayName, "version": item.Version, "source": item.Source}
			})
			return map[string]any{"items": items, "total": len(installed), "truncated": cut}
		})
}
