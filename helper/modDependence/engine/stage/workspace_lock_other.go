//go:build !windows && !linux && !darwin

package stage

// 文件职责：保留缺少文件锁平台的暂存。使用：非正式支持平台。边界：不发布或读取可用于跨进程回收的凭据。

import (
	"errors"
	"os"
)

// 职责：拒绝没有跨进程文件锁的回收。使用：凭据操作。边界：同进程释放仍核对内存证据。
func lockWorkspaceReceipt(*os.File) (bool, error) {
	return false, errors.New("当前平台不支持暂存凭据锁")
}
