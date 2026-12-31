//go:build linux || darwin

package stage

// 文件职责：为开发平台提供工作区凭据的跨进程锁。使用：准备、回收。边界：文件关闭或进程退出时释放。

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// 职责：非阻塞占用凭据。使用：准备和恢复。边界：已有进程使用时跳过该工作区。
func lockWorkspaceReceipt(file *os.File) (bool, error) {
	err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return false, nil
	}
	return err == nil, err
}
