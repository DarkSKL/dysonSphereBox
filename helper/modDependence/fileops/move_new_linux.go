package fileops

// 文件职责：在 Linux 上排他改名；使用：MoveNew 的提交步骤；边界：不支持时返回错误，禁止覆盖降级。

import (
	"os"

	"golang.org/x/sys/unix"
)

// renameNew 职责：原子移动文件或目录；使用：同卷提交；边界：内核拒绝同时出现的目标。
func renameNew(source, target string, _ os.FileInfo) error {
	return unix.Renameat2(unix.AT_FDCWD, source, unix.AT_FDCWD, target, unix.RENAME_NOREPLACE)
}
