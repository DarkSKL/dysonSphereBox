//go:build !windows

package fileops

// 文件职责：读取非 Windows 文件系统中的文件或目录身份。
// 使用：资源导入、来源切换和重启恢复时对照原始对象。
// 边界：拒绝链接和特殊文件，身份只用于本机对象核验，内容仍需单独比对。

import (
	"fmt"
	"os"
	"syscall"
)

// FileIdentity 职责：用设备编号和 inode 核验文件身份。使用：非 Windows 的来源切换与导入检查。边界：不跟随符号链接。
func FileIdentity(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 || (!info.IsDir() && !info.Mode().IsRegular()) {
		return "", fmt.Errorf("不能登记链接或特殊文件：%s", path)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", fmt.Errorf("无法读取资源文件标识")
	}
	return fmt.Sprintf("%x-%x", stat.Dev, stat.Ino), nil
}
