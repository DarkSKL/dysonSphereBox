package modDependence

// 文件职责：提供 BepInEx 前置框架安装、卸载、更新和状态检测的 Wails 服务。
// 使用：设置页、Mod 页或开服准备流程需要维护 BepInEx 环境时调用。
// 边界：服务层编排卸载事务和审计日志，运行占用检查、下载、解压与文件校验由写入入口统一负责。

import (
	"context"
	"fmt"
	"path/filepath"

	"DysonSphereBox/constant/logging"
	"DysonSphereBox/core"
	bepinexAudit "DysonSphereBox/helper/modDependence/audit/bepinex"
	bepinexContract "DysonSphereBox/helper/modDependence/bepinex/contract"
	bepinexInstall "DysonSphereBox/helper/modDependence/bepinex/install"
	"DysonSphereBox/helper/modDependence/bepinex/mutation"
	"DysonSphereBox/helper/modDependence/bepinex/remote"
	bepinexStatus "DysonSphereBox/helper/modDependence/bepinex/status"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/engine/task"
	"DysonSphereBox/helper/modDependence/gamepath"
	systemHelper "DysonSphereBox/helper/system"
)

// BepInExService 提供前端可调用的 BepInEx 安装、卸载、检测和更新能力。
// 职责：编排 BepInEx 前置框架相关 Wails 服务方法、卸载后的数据库记录清理并记录操作日志。
// 使用：设置页、Mod 页或开服准备流程需要检测/安装/卸载 BepInEx 时调用。
// 边界：服务层负责记录操作日志与事务编排，具体文件下载、解压和状态检测由 helper 层完成。
type BepInExService struct {
}

// Install 安装 BepInEx 前置框架。
// 职责：触发 BepInEx 安装并记录安装结果。
// 使用：设置页或 Mod 页需要补齐前置环境时调用；失败会记录系统日志并返回错误。
// 边界：下载、解压、Doorstop 配置修复由 helper 处理，服务层不直接操作游戏目录。
// @MCP:tool
// @MCP:name install_bepinex
// @MCP:group mod
// @MCP:description 安装 BepInEx 前置框架到当前游戏目录；已满足时跳过或修复，不卸载已安装 Mod
// @MCP:displayName 安装 BepInEx
// @MCP:prompt 适用场景：当用户需要「安装 BepInEx」相关能力时使用。
// @MCP:prompt 使用规则：执行前确认必要参数与前置条件；按真实执行回执反馈结果，失败时说明原因，未获成功回执不得宣称完成。
// @MCP:domain mod
// @MCP:access write
// @MCP:destructive false
// @MCP:handler toolInstallBepInEx
func (service *BepInExService) Install() (*bepinexContract.BepInExInstallResult, error) {
	return service.installFramework(nil)
}

// InstallForGame 职责：在设置页确认的游戏目录安装或修复 BepInEx；使用：提交确认时传入绝对目录；边界：目录已切换时请重新确认。
func (service *BepInExService) InstallForGame(expectedGameDir string) (*bepinexContract.BepInExInstallResult, error) {
	return service.installFramework(&expectedGameDir)
}

// installFramework 职责：在写入许可内选定安装目录并记录结果；使用：新旧安装入口；边界：旧入口在取得许可后读取配置，设置页入口还须匹配确认目录。
func (service *BepInExService) installFramework(expectedGameDir *string) (*bepinexContract.BepInExInstallResult, error) {
	release, err := task.Acquire()
	if err != nil {
		return nil, err
	}
	defer release()

	var result *bepinexContract.BepInExInstallResult
	gameDir, err := service.frameworkGameDir(expectedGameDir)
	if err == nil {
		result, err = bepinexInstall.InstallAt(context.Background(), gameDir)
	}
	if err != nil {
		bepinexAudit.RecordBepInExFailure("install", "BepInEx 安装失败", err)
		return nil, err
	}

	bepinexAudit.RecordBepInExInstallResult("install", result)
	return result, nil
}

// Uninstall 职责：卸载当前游戏的 BepInEx 和关联文件记录；使用：设置页明确确认后；边界：文件暂存和归属清理一并提交，只处理当前游戏根。
// @MCP:tool
// @MCP:name uninstall_bepinex
// @MCP:group mod
// @MCP:description 卸载当前游戏目录中的 BepInEx 前置框架并清理对应安装与同步记录；不会删除游戏本体
// @MCP:displayName 卸载 BepInEx
// @MCP:prompt 适用场景：当用户需要「卸载 BepInEx」相关能力时使用。
// @MCP:prompt 使用规则：执行前确认卸载范围，不会删除游戏本体；按真实返回说明结果。
// @MCP:domain mod
// @MCP:access write
// @MCP:destructive true
// @MCP:handler toolUninstallBepInEx
func (service *BepInExService) Uninstall() (*bepinexContract.BepInExUninstallResult, error) {
	gameDir, err := gamepath.GetConfiguredGameDir()
	if err != nil {
		return nil, err
	}
	return service.UninstallForGame(gameDir, false)
}

// UninstallForGame 职责：按设置页确认的游戏目录卸载框架或清理缺失框架的登记；使用：前端提交确认时传入绝对目录；边界：过期根请求、占位和受保护备份会阻止操作。
func (service *BepInExService) UninstallForGame(expectedGameDir string, recordsOnly bool) (*bepinexContract.BepInExUninstallResult, error) {
	release, err := task.Acquire()
	if err != nil {
		return nil, err
	}
	defer release()

	gameDir, err := service.frameworkGameDir(&expectedGameDir)
	if err != nil {
		return nil, err
	}
	result, err := service.uninstallFrameworkAt(gameDir, recordsOnly)
	if result != nil && !result.Skipped {
		task.Reset()
		if result.Removed {
			bepinexAudit.RecordBepInExUninstallSuccess(result)
		} else {
			systemHelper.RecordLogSilently(systemHelper.LogEntry{
				Namespace: "modDependence.bepInEx.clearMissingRecords",
				Source:    "backend.bepInEx", Handler: "User", Level: logging.Info,
				Action: result.Message, Reason: "确认框架缺失后提交本根登记清理", Data: map[string]interface{}{"gameDir": gameDir},
			})
		}
	}
	if err != nil {
		bepinexAudit.RecordBepInExFailure("uninstall", "BepInEx 卸载或暂存清理未完成", err)
	}
	return result, err
}

// frameworkGameDir 职责：核对设置页确认的目录并返回本次操作根；使用：持写入许可的安装和卸载入口；边界：仅旧安装入口可以省略确认目录。
func (service *BepInExService) frameworkGameDir(expectedGameDir *string) (string, error) {
	if expectedGameDir != nil && !filepath.IsAbs(*expectedGameDir) {
		return "", fmt.Errorf("请确认一个绝对游戏目录后再操作")
	}
	gameDir, err := gamepath.GetConfiguredGameDir()
	if err != nil {
		return "", err
	}
	if expectedGameDir != nil && !paths.Equal(gameDir, *expectedGameDir) {
		return "", fmt.Errorf("游戏目录已变化，请在设置页重新确认后操作")
	}
	return gameDir, nil
}

// Update 更新或补装 BepInEx 前置框架。
// 职责：在未安装时执行安装，在已安装时返回跳过结果。
// 使用：前端点击更新/修复 BepInEx 时调用。
// 边界：当前版本已安装时跳过重复安装，并返回可展示的跳过结果。
// 逻辑流：1. 读取当前状态 => 2. 已安装则返回跳过结果 => 3. 未安装则调用安装 helper => 4. 记录更新结果。
// @MCP:tool
// @MCP:name update_bepinex
// @MCP:group mod
// @MCP:description 更新或补装 BepInEx 前置框架；当前已安装时跳过，不删除已安装 Mod
// @MCP:displayName 更新 BepInEx
// @MCP:prompt 适用场景：当用户需要「更新 BepInEx」相关能力时使用。
// @MCP:prompt 使用规则：执行前确认目标对象与影响范围，明确不可恢复风险；严格按真实执行回执反馈，失败时说明原因，未获成功回执不得宣称完成。
// @MCP:domain mod
// @MCP:access write
// @MCP:destructive true
// @MCP:handler toolUpdateBepInEx
func (service *BepInExService) Update() (*bepinexContract.BepInExInstallResult, error) {
	release, err := task.Acquire()
	if err != nil {
		return nil, err
	}
	defer release()
	gameDir, err := gamepath.GetConfiguredGameDir()
	if err != nil {
		return nil, err
	}
	if err := mutation.CheckAvailable(core.GLOBAL.DB, gameDir); err != nil {
		return nil, err
	}
	status := bepinexStatus.CheckBepInExStatus(gameDir)
	if status.Installed {
		if err := mutation.CheckSelectedGame(gameDir); err != nil {
			return nil, err
		}
		result := &bepinexContract.BepInExInstallResult{
			GameDir:   status.GameDir,
			Installed: false,
			Skipped:   true,
			Message:   "BepInEx 已安装，跳过重复安装",
			Status:    status,
		}
		bepinexAudit.RecordBepInExInstallResult("update", result)
		return result, nil
	}

	result, err := bepinexInstall.InstallAt(context.Background(), gameDir)
	if err != nil {
		bepinexAudit.RecordBepInExFailure("update", "BepInEx 更新失败", err)
		return nil, err
	}

	bepinexAudit.RecordBepInExInstallResult("update", result)
	return result, nil
}

// GetLatestVersion 返回可用的最新 BepInEx 包信息。
// 职责：查询远端可用的最新 BepInEx 包元数据。
// 使用：前端展示可安装版本或更新提示时调用。
// 边界：读取前会先确认游戏目录配置有效，避免在未配置路径时做远端请求。
func (service *BepInExService) GetLatestVersion() (*bepinexContract.BepInExPackage, error) {
	if _, err := gamepath.GetConfiguredGameDir(); err != nil {
		return nil, err
	}

	return remote.ResolveLatestBepInExPackage()
}

// GetStatus 返回当前配置游戏目录下的 BepInEx 状态。
// 职责：读取当前游戏目录中的 BepInEx 文件和配置状态。
// 使用：设置页、Mod 页和开服页刷新前置框架状态时调用。
// 边界：未配置游戏目录时返回错误，不猜测默认路径。
// @MCP:tool
// @MCP:name get_bepinex_status
// @MCP:group mod
// @MCP:description 查询当前游戏目录 BepInEx 前置框架的安装状态、版本与缺失文件；只读，不执行安装修复
// @MCP:displayName 查询 BepInEx 状态
// @MCP:prompt 适用场景：当用户需要「查询 BepInEx 状态」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolGetBepInExStatus
func (service *BepInExService) GetStatus() (*bepinexContract.BepInExStatus, error) {
	gameDir, err := gamepath.GetConfiguredGameDir()
	if err != nil {
		return nil, err
	}

	status := bepinexStatus.CheckBepInExStatus(gameDir)
	if !status.Installed {
		status.CanClearMissingRecords = service.canClearMissingFrameworkRecords(gameDir)
	}
	return &status, nil
}

// SearchAndLoadBepInEx 检测用户指定路径或已配置路径中的 BepInEx 状态。
// 职责：根据用户选择路径或当前配置路径检测 BepInEx 状态。
// 使用：前端选择游戏目录后调用，用于立即刷新前置框架状态。
// 边界：指定路径不会在此处写入配置；空路径时回退到 GetStatus。
func (service *BepInExService) SearchAndLoadBepInEx(selectedPath string) (*bepinexContract.BepInExStatus, error) {
	if selectedPath != "" {
		return bepinexStatus.SearchAndLoadBepInEx(selectedPath)
	}

	return service.GetStatus()
}
