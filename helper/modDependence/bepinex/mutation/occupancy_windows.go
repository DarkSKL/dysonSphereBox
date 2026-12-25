package mutation

// 文件职责：在 Windows 上发现不允许移动或删除的框架对象。
// 使用：移动文件或目录树前；边界：只短暂打开检查权限，从不终止进程或删除对象。

import (
	"fmt"

	"golang.org/x/sys/windows"
)

// checkDeleteAccess 职责：探测常规对象是否被拒绝删除共享；使用：移动前，包括目录内部文件；边界：句柄立即关闭，实际移动仍判断占用。
func checkDeleteAccess(path string) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	handle, err := windows.CreateFile(name, windows.DELETE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return fmt.Errorf("框架文件被占用或不可移动 %s: %w", path, err)
	}
	return windows.CloseHandle(handle)
}
