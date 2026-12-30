package factory

// 文件职责：蓝图建造页的一次性文件授权与整图同步入口。
// 边界：与手动导出使用相同的校验规则，独立于资源库的导入和启用流程。路径来自系统保存框。

import (
	"fmt"

	"DysonSphereBox/core"
	"DysonSphereBox/helper/environment"
	factoryHelper "DysonSphereBox/helper/factory"
	contract "DysonSphereBox/helper/factory/contract"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// SelectBlueprintSyncFile 职责：在已确认的游戏蓝图目录选定文件。取消选择时维持原状态，不创建文件。
func (s *Service) SelectBlueprintSyncFile(name string) (contract.BlueprintSyncTarget, error) {
	var empty contract.BlueprintSyncTarget
	root := (environment.Resolver{}).ResolveBlueprintRoot()
	if root.NeedConfirm || !root.Exists || root.Path == "" {
		return empty, fmt.Errorf("请先在盒子资源页确认游戏蓝图目录")
	}
	if core.GLOBAL.RuntimeContext == nil {
		return empty, fmt.Errorf("桌面运行时尚未初始化")
	}
	target, err := runtime.SaveFileDialog(core.GLOBAL.RuntimeContext, runtime.SaveDialogOptions{
		Title:            "选择整图自动同步的游戏蓝图文件",
		DefaultDirectory: root.Path, DefaultFilename: factoryHelper.ExportName(name),
		CanCreateDirectories: true,
		Filters:              []runtime.FileFilter{{DisplayName: "游戏蓝图 (*.txt)", Pattern: "*.txt"}},
	})
	if err != nil || target == "" {
		return empty, err
	}
	return s.blueprintSync.Select(root.Path, target)
}

// WriteBlueprintSyncFile 职责：只更新当前会话中已选择的游戏文件。目录不可用时保留原文件。
func (s *Service) WriteBlueprintSyncFile(token, text string) error {
	root := (environment.Resolver{}).ResolveBlueprintRoot()
	if root.NeedConfirm || !root.Exists {
		return fmt.Errorf("游戏蓝图目录已不可用，请重新选择文件")
	}
	return s.blueprintSync.Write(root.Path, token, text)
}

// CloseBlueprintSyncFile 职责：停止整图同步。关闭会话不删除已写入的游戏文件。
func (s *Service) CloseBlueprintSyncFile(token string) {
	s.blueprintSync.Close(token)
}
