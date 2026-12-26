package desktop

// 文件职责：封装环境页多文件与单目录系统选择器。
// 使用：导入、导出及选择游戏根目录时调用。
// 边界：不修改配置，不代替后续文件校验，保留取消和运行时错误的区别。

import (
	"fmt"

	"DysonSphereBox/core"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// SelectFiles 打开多文件选择器。
// 职责：封装 RuntimeContext 校验和 Wails 多文件对话框调用。
// 使用：环境导入文件选择方法复用。
// 边界：RuntimeContext 缺失时返回错误；用户取消不视为错误。
func SelectFiles(title, description, pattern string, includeAll bool) ([]string, error) {
	if core.GLOBAL.RuntimeContext == nil {
		return nil, fmt.Errorf("app context is not initialized")
	}
	filters := []runtime.FileFilter{{DisplayName: description, Pattern: pattern}}
	if includeAll {
		filters = append(filters, runtime.FileFilter{DisplayName: "所有文件 (*.*)", Pattern: "*.*"})
	}
	paths, err := runtime.OpenMultipleFilesDialog(core.GLOBAL.RuntimeContext, runtime.OpenDialogOptions{
		Title:   title,
		Filters: filters,
	})
	if err != nil {
		return nil, err
	}
	return paths, nil
}

// SelectDirectory 打开目录选择器。
// 职责：封装 RuntimeContext 校验和 Wails 目录对话框调用。
// 使用：Mod 目录导入和导出目录选择方法复用。
// 边界：RuntimeContext 缺失时返回错误；用户取消时保留空列表，调用方按原入口约定处理错误。
func SelectDirectory(title string) ([]string, error) {
	if core.GLOBAL.RuntimeContext == nil {
		return []string{}, fmt.Errorf("app context is not initialized")
	}
	path, err := runtime.OpenDirectoryDialog(core.GLOBAL.RuntimeContext, runtime.OpenDialogOptions{
		Title:                title,
		CanCreateDirectories: true,
	})
	if path == "" {
		return []string{}, err
	}
	return []string{path}, err
}
