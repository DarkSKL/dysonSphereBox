//go:build !windows

package market

// 文件职责：在非 Windows 平台预检与发布市场索引及恢复日志。
// 使用：索引预检和社区模组发布时调用；边界：只提交已校验的同卷文件。

import (
	"os"

	"DysonSphereBox/helper/modDependence/fileops"
)

// checkIndexAccess 职责：保留跨平台预检入口。使用：创建同目录暂存文件前调用。边界：非 Windows 通过实际创建和改名验证目录权限。
func checkIndexAccess(string) error { return nil }

// checkModIndexAccess 职责：核对社区索引预检快照；使用：社区模组暂存前；边界：实际替换权限由提交时检查。
func checkModIndexAccess(file modIndexGuard) error { return file.verify() }

// moveModIndexFile 职责：发布同卷索引或日志文件；使用：发布和回滚；边界：复核证据，首次发布只使用排他移动。
func moveModIndexFile(source, target modIndexGuard, backups ...modIndexGuard) error {
	if err := checkModIndexMove(source, target, backups); err != nil {
		return err
	}
	if target.evidence.ID == "" {
		return fileops.MoveNew(source.path, target.path)
	}
	return os.Rename(source.path, target.path)
}
