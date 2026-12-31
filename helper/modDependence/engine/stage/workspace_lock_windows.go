package stage

// 文件职责：防止另一 Windows 进程回收在途工作区。使用：准备和恢复时锁定同一份凭据。边界：句柄关闭或进程退出即释放。

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// 职责：不等待地锁定凭据字节。使用：登记与恢复。边界：锁区和凭据正文分离。
func lockWorkspaceReceipt(file *os.File) (bool, error) {
	lock := windows.Overlapped{Offset: maxWorkspaceReceipt}
	err := windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &lock)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return false, nil
	}
	return err == nil, err
}
