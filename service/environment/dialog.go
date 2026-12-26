package environment

// 文件职责：为环境资源选择导入文件、目录及导出位置。
// 使用：前端在提交写入请求前取得用户选择。
// 边界：对话框不写配置，不授权覆盖，取消时按各入口约定返回。

import "DysonSphereBox/helper/environment/desktop"

// SelectModImportPaths 打开 Mod 导入路径选择器。
// 职责：选择 zip 包或独立 DLL 文件，供前端继续调用 ImportMod；目录型 Mod 可通过 SelectModImportDirectory 选择。
// 使用：环境页点击“导入 Mod”时调用。
// 边界：用户取消时返回 Canceled=true；不验证 zip 内容是否为有效 Mod。
func (service *EnvironmentManagerService) SelectModImportPaths() (EnvironmentPathSelection, error) {
	return service.pathSelection(desktop.SelectFiles("选择 Mod 压缩包", "Mod 文件 (*.zip;*.dll)", "*.zip;*.dll", true))
}

// SelectModImportDirectory 打开目录型 Mod 选择器。
// 职责：选择一个目录型 Mod 根目录，供前端继续调用 ImportMod。
// 使用：环境页点击“导入 Mod 目录”时调用。
// 边界：用户取消时返回空路径；不判断目录内是否包含 manifest 或插件文件。
func (service *EnvironmentManagerService) SelectModImportDirectory() (EnvironmentPathSelection, error) {
	return service.pathSelection(desktop.SelectDirectory("选择 Mod 目录"))
}

// SelectBlueprintImportFiles 打开蓝图文件导入选择器。
// 职责：选择 .txt、.bp 或 .json 蓝图文件，供前端继续调用 ImportBlueprintFiles。
// 使用：环境页蓝图标签点击导入时调用。
// 边界：用户取消时返回 Canceled=true；文件内容校验仍由导入流程负责。
func (service *EnvironmentManagerService) SelectBlueprintImportFiles() (EnvironmentPathSelection, error) {
	return service.pathSelection(desktop.SelectFiles("选择蓝图文件", "蓝图文件 (*.txt;*.bp;*.json)", "*.txt;*.bp;*.json", true))
}

// SelectBlueprintRootDirectory 打开真实蓝图根目录选择器。
// 职责：让用户在自动探测失败或需要覆盖默认路径时选择蓝图根目录。
// 使用：环境页蓝图目录未确认或用户主动更换目录时调用。
// 边界：只返回目录路径，不写配置；保存必须继续调用 SetEnvironmentRootDirectory。
func (service *EnvironmentManagerService) SelectBlueprintRootDirectory() (EnvironmentPathSelection, error) {
	return service.pathSelection(desktop.SelectDirectory("选择蓝图根目录"))
}

// SelectSaveImportFiles 打开存档文件导入选择器。
// 职责：选择一个或多个存档文件，供前端继续调用 ImportSaves。
// 使用：环境页存档标签点击导入时调用。
// 边界：用户取消时返回 Canceled=true；不解析存档内部结构。
func (service *EnvironmentManagerService) SelectSaveImportFiles() (EnvironmentPathSelection, error) {
	return service.pathSelection(desktop.SelectFiles("选择存档文件", "戴森球计划存档 (*.dsv)", "*.dsv", true))
}

// SelectSaveRootDirectory 打开真实存档根目录选择器。
// 职责：让用户在自动探测失败或需要覆盖默认路径时选择存档根目录。
// 使用：环境页存档目录未找到或用户主动更换目录时调用。
// 边界：只返回目录路径，不写配置；保存必须继续调用 SetEnvironmentRootDirectory。
func (service *EnvironmentManagerService) SelectSaveRootDirectory() (EnvironmentPathSelection, error) {
	return service.pathSelection(desktop.SelectDirectory("选择存档根目录"))
}

// SelectEnvironmentExportDirectory 打开资源导出目录选择器。
// 职责：选择蓝图或存档导出的目标目录。
// 使用：ExportBlueprint 和 ExportSave 前由前端调用。
// 边界：只返回目录路径，不创建导出文件，不覆盖目标文件。
func (service *EnvironmentManagerService) SelectEnvironmentExportDirectory() (EnvironmentPathSelection, error) {
	return service.pathSelection(desktop.SelectDirectory("选择导出目标目录"))
}

// SelectMechaImportFiles 职责：选择机甲皮肤文件；使用：机甲导入入口；边界：取消不触发写入。
func (service *EnvironmentManagerService) SelectMechaImportFiles() (EnvironmentPathSelection, error) {
	paths, err := desktop.SelectFiles("选择机甲皮肤", "机甲皮肤 (*.mecha)", "*.mecha", false)
	return EnvironmentPathSelection{Paths: paths, Canceled: len(paths) == 0}, err
}

// SelectShellImportFiles 职责：选择球壳文本；使用：球壳库导入入口；边界：文件内容在导入时验证。
func (service *EnvironmentManagerService) SelectShellImportFiles() (EnvironmentPathSelection, error) {
	paths, err := desktop.SelectFiles("选择戴森球壳", "球壳文本 (*.txt)", "*.txt", false)
	return EnvironmentPathSelection{Paths: paths, Canceled: len(paths) == 0}, err
}

// SelectMechaRootDirectory 职责：选择机甲目录；使用：手动配置；边界：仅返回路径，不保存。
func (service *EnvironmentManagerService) SelectMechaRootDirectory() (EnvironmentPathSelection, error) {
	paths, err := desktop.SelectDirectory("选择游戏机甲皮肤目录")
	return EnvironmentPathSelection{Paths: paths, Canceled: len(paths) == 0}, err
}

// pathSelection 职责：统一普通资源选择器的返回值；使用：模组、蓝图、存档和导出目录入口。
// 边界：运行时失败返回零值；机甲与球壳沿用各自的错误返回结构，不走此转换。
func (*EnvironmentManagerService) pathSelection(paths []string, err error) (EnvironmentPathSelection, error) {
	if err != nil {
		return EnvironmentPathSelection{}, err
	}
	return EnvironmentPathSelection{Paths: paths, Canceled: len(paths) == 0}, nil
}
