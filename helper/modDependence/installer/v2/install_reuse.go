package v2

// 文件职责：跳过已成功安装的同版本 Thunderstore 主包。
// 使用：安装入口在创建会话之前调用。
// 边界：手动导入和仅缺少受管文件的主包进入正常安装流程，其他校验错误阻止安装。

import (
	"errors"
	"path/filepath"

	modDTO "DysonSphereBox/apiDefinition/modDependence"
	sourceConstant "DysonSphereBox/constant/modDependence/source"
	bepinexStatus "DysonSphereBox/helper/modDependence/bepinex/status"
	"DysonSphereBox/helper/modDependence/gamepath"
	"DysonSphereBox/helper/modDependence/installer/contract"
	"DysonSphereBox/helper/modDependence/installer/shared"
	"DysonSphereBox/helper/modDependence/installer/v2/installmanifest"
	progressEvent "DysonSphereBox/helper/modDependence/installer/v2/progress/event"
	"DysonSphereBox/helper/modDependence/modownership"
)

// reuseInstalledRoot 构造同版本主包的跳过结果。
// 职责：核实同版本主包和已关联组件。使用：ResetSession 安装入口。
// 边界：纯缺失返回空结果交由批次按组件补齐，其他错误原样返回。
func reuseInstalledRoot(pack modDTO.RemoteModPackageDTO) (*contract.PackageInstallResult, error) {
	if pack.Source != sourceConstant.ModSourceThunderstore {
		return nil, nil
	}
	previous, err := installmanifest.CapturePreviousPackage(pack.Key)
	if err != nil || previous == nil {
		return nil, err
	}
	gameDir, err := gamepath.GetConfiguredGameDir()
	if err != nil {
		return nil, err
	}
	db, err := shared.RequireDatabase()
	if err != nil {
		return nil, err
	}
	plan, err := modownership.NewPlan(db, filepath.Join(gameDir, "BepInEx"))
	if err != nil {
		return nil, err
	}
	if err := plan.CheckReuse(pack.Key); err != nil {
		if errors.Is(err, modownership.ErrManagedFileMissing) {
			return nil, nil
		}
		return nil, err
	}
	progressEvent.Package(pack.Key, "done", "同版本已安装，跳过重复安装", 100)
	return &contract.PackageInstallResult{PackageKey: pack.Key, PackageName: pack.DisplayName, GameDir: gameDir,
		PluginRoot: filepath.Join(gameDir, "BepInEx", "plugins"), Installed: true, Skipped: true,
		Message: "同版本已安装，跳过重复安装", BepInExStatus: bepinexStatus.CheckBepInExStatus(gameDir)}, nil
}
