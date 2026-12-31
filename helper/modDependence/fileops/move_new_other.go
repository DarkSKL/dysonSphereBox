//go:build !windows

package fileops

// 文件职责：在非 Windows 系统同时支持文件及目录提交。
// 使用：MoveNew 调用；边界：不跟随源链接，不做 Windows 专用退避。

import "os"

// moveNew 职责：核对来源类型和目标空位；使用：将普通文件或整个目录原样移入新位置。
// 边界：目标存在时拒绝移动，不回退为覆盖复制。
func moveNew(source, target string) error {
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return os.ErrInvalid
	}
	if err := checkMoveTarget(target); err != nil {
		return err
	}
	return renameNew(source, target, info)
}
