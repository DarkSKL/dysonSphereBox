package main

// 文件职责：托管游戏目录选择对话框。使用：由根绑定沿用原来的方法。边界：目录校验和持久化不涉及实时游戏桥或模型。

import (
	"DysonSphereBox/core"
	systemHelper "DysonSphereBox/helper/system"
	"DysonSphereBox/utils/dysonsphere"
	"fmt"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// SelectDysonSphereDirectory 打开系统目录选择器并保存戴森球计划游戏目录。
// 职责：通过 Wails 目录选择器读取用户选择，归一化为游戏目录后写入配置并记录日志。
// 使用：前端需要用户手动选择游戏目录时调用；选择成功后写入配置并记录操作日志。
// 边界：用户取消选择时返回空路径且不视为错误；无法归一化为游戏目录时返回原路径但不写入配置。
func (a *App) SelectDysonSphereDirectory() (string, error) {
	if a.ctx == nil {
		err := fmt.Errorf("app context is not initialized")
		systemHelper.RecordGamePathFailure("selectGamePath", "用户选择游戏目录失败", err, "")
		return "", err
	}

	dirPath, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择戴森球计划安装目录",
	})
	if err != nil || dirPath == "" {
		if err == nil {
			return dirPath, nil
		}
		systemHelper.RecordGamePathFailure("selectGamePath", "用户选择游戏目录失败", err, dirPath)
		return dirPath, err
	}

	normalizedDirPath := dysonsphere.NormalizeDir(dirPath)
	if normalizedDirPath == "" {
		return dirPath, nil
	}

	if core.GLOBAL.Configure == nil || core.GLOBAL.Configure.GameStartFilePath == nil {
		err := fmt.Errorf("configure is not initialized")
		systemHelper.RecordGamePathFailure("selectGamePath", "用户选择游戏目录失败", err, normalizedDirPath)
		return "", err
	}
	previousPath, readErr := core.GLOBAL.Configure.GameStartFilePath.Get()
	if err := core.GLOBAL.Configure.GameStartFilePath.Set(normalizedDirPath); err != nil {
		systemHelper.RecordGamePathFailure("selectGamePath", "用户选择游戏目录失败", err, normalizedDirPath)
		return "", err
	}

	if readErr != nil || dysonsphere.NormalizeDir(previousPath) != normalizedDirPath {
		systemHelper.RecordGamePathSuccess("selectGamePath", "用户已选择游戏目录", normalizedDirPath, "manual")
	}
	return normalizedDirPath, nil
}
