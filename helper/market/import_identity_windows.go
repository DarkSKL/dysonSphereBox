package market

// 文件职责：预检市场索引在 Windows 环境中的替换权限。
// 使用：提交前检查现有索引是否可写。
// 边界：不写入或替换索引，不读取资源文件身份。

import (
	"fmt"

	"golang.org/x/sys/windows"
)

// checkIndexAccess 职责：检查已有索引是否允许原子替换。使用：写入任何资源前检测 Windows 共享冲突。
// 边界：只申请访问权限，不触发删除或改名，提交时仍需处理新出现的占用。
func checkIndexAccess(path string) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	handle, err := windows.CreateFile(name, windows.DELETE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return fmt.Errorf("导入索引被占用或不可替换：%w", err)
	}
	return windows.CloseHandle(handle)
}
