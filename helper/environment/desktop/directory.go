package desktop

// 文件职责：打开环境资源目录。
// 使用：资源服务按授权分别选择创建或只打开既有目录。
// 边界：不打开文件，不替用户补建未经确认的真实游戏目录。

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	environmentHelper "DysonSphereBox/helper/environment"
)

// OpenLibraryDirectory 职责：按资源库固定片段定位并打开目录；使用：资源页查看客户端镜像或存档快照。
// 边界：调用者只传内置目录片段，真实游戏目录不可使用此入口。
func OpenLibraryDirectory(parts ...string) error {
	path, err := (environmentHelper.Resolver{}).LibraryRoot(parts...)
	if err != nil {
		return err
	}
	return OpenDirectory(path)
}

// OpenDirectory 创建并打开指定目录。
// 职责：为环境页目录入口提供统一打开行为。
// 使用：OpenModLibraryDir、OpenBlueprintLibraryDir 和 OpenSaveLibraryDir 调用。
// 边界：仅限客户端资源库或已由机甲服务确认可创建的目录，不推断用户授权。
func OpenDirectory(path string) error {
	if path == "" {
		return fmt.Errorf("目录路径为空")
	}
	if err := os.MkdirAll(path, 0755); err != nil {
		return fmt.Errorf("创建目录失败: %w", err)
	}
	return openDirectoryInFileManager(path)
}

// OpenExistingDirectory 打开已经存在的目录。
// 职责：为真实游戏目录入口提供不创建目录的打开行为。
// 使用：OpenModRealDir、OpenBlueprintRealDir 和 OpenSaveRealDir 等真实目录入口调用。
// 边界：目录不存在或不是目录时返回错误，不尝试创建或修复。
func OpenExistingDirectory(path string) error {
	if path == "" {
		return fmt.Errorf("目录路径为空")
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("检查目录失败: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("路径不是目录")
	}
	return openDirectoryInFileManager(path)
}

// openDirectoryInFileManager 使用系统文件管理器打开目录。
// 职责：绕过 Wails URL scheme 限制，直接交给操作系统打开本地目录。
// 使用：OpenDirectory 和 OpenExistingDirectory 完成路径校验后调用。
// 边界：只打开目录，不创建、不删除、不定位具体文件；未知平台返回可读错误。
func openDirectoryInFileManager(dir string) error {
	path, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("解析目录失败: %w", err)
	}
	var command *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		command = exec.Command("explorer.exe", path)
	case "darwin":
		command = exec.Command("open", path)
	case "linux":
		command = exec.Command("xdg-open", path)
	default:
		return fmt.Errorf("当前平台不支持打开目录: %s", runtime.GOOS)
	}
	if err := command.Start(); err != nil {
		return fmt.Errorf("打开目录失败: %w", err)
	}
	return nil
}
