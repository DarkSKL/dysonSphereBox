package mod

// 文件职责：按原服务契约处理 BepInEx。使用：检查安装、执行变更。边界：不直接写入文件，不绕过全局操作锁。

import (
	"context"
	"errors"
	"fmt"

	"DysonSphereBox/agent/toolkit"
	bepinexContract "DysonSphereBox/helper/modDependence/bepinex/contract"
)

// bepOptions 职责：区分 BepInEx 只读与写入。使用：调用时核对授权和依赖。边界：无参入口仍拒绝额外字段。
func (s Tools) bepOptions(write bool) toolkit.AdaptOptions {
	if write {
		return s.mutation(s.BepInEx != nil, "BepInEx 服务不可用")
	}
	return toolkit.AdaptOptions{Guard: toolkit.Require(s.BepInEx != nil, "BepInEx 服务不可用")}
}

// ToolGetBepInExStatus 职责：查询 BepInEx 状态。使用：返回组件摘要。边界：缺失结果不能解释为未安装。
func (s Tools) ToolGetBepInExStatus() toolkit.Handler {
	return toolkit.AdaptEmpty(s.bepOptions(false), func(context.Context) (map[string]any, error) {
		status, err := s.BepInEx.GetStatus()
		if err != nil {
			return nil, err
		}
		if status == nil {
			return nil, errors.New("未获取到 BepInEx 状态")
		}
		return bepStatus(*status), nil
	}, nil)
}

// bepChange 职责：绑定安装或更新。使用：复用业务回执结构。边界：空回执不算成功。
func (s Tools) bepChange(action string, run func() (*bepinexContract.BepInExInstallResult, error)) toolkit.Handler {
	return toolkit.AdaptEmpty(s.bepOptions(true), func(context.Context) (*bepinexContract.BepInExInstallResult, error) {
		result, err := run()
		if err == nil && result == nil {
			return nil, fmt.Errorf("未获取到 BepInEx %s结果", action)
		}
		return result, err
	}, func(result *bepinexContract.BepInExInstallResult) any {
		payload := map[string]any{
			"installed": result.Installed, "skipped": result.Skipped, "message": result.Message,
			"status": bepStatus(result.Status),
		}
		if result.Package != nil {
			payload["package"] = map[string]any{
				"fullName": result.Package.FullName, "owner": result.Package.Owner,
				"name": result.Package.Name, "version": result.Package.Version,
			}
		}
		return payload

	})
}

// ToolInstallBepInEx 职责：安装框架。使用：调用安装服务。边界：保留跳过状态。
func (s Tools) ToolInstallBepInEx() toolkit.Handler { return s.bepChange("安装", s.BepInEx.Install) }

// ToolUpdateBepInEx 职责：更新框架。使用：调用更新服务。边界：不自行决定目标版本。
func (s Tools) ToolUpdateBepInEx() toolkit.Handler { return s.bepChange("更新", s.BepInEx.Update) }

// ToolUninstallBepInEx 职责：卸载框架。使用：调用卸载服务。边界：不输出被移除文件的绝对路径。
func (s Tools) ToolUninstallBepInEx() toolkit.Handler {
	return toolkit.AdaptEmpty(s.bepOptions(true), func(context.Context) (map[string]any, error) {
		result, err := s.BepInEx.Uninstall()
		if err != nil {
			return nil, err
		}
		if result == nil {
			return nil, errors.New("未获取到 BepInEx 卸载结果")
		}
		return map[string]any{
			"removed": result.Removed, "skipped": result.Skipped, "message": result.Message,
			"removedCount": len(result.RemovedPaths), "status": bepStatus(result.Status),
		}, nil
	}, nil)
}

// bepStatus 职责：提炼组件状态。使用：查询与写入回执共用。边界：最多列出 20 个缺失项。
func bepStatus(status bepinexContract.BepInExStatus) map[string]any {
	missing, cut := toolkit.ClipSlice(status.MissingFiles, 20, func(file string) string { return file })
	return map[string]any{
		"installed": status.Installed, "installedVersion": status.InstalledVersion,
		"missingFiles": missing, "missingFilesTruncated": cut,
		"coreExists": status.CoreExists, "preloaderExists": status.PreloaderExists,
		"winHTTPExists": status.WinHTTPExists, "doorstopExists": status.DoorstopExists, "doorstopValid": status.DoorstopValid,
	}
}
