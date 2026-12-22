package fileops

// 文件职责：读取 Windows 文件卷中的文件或目录身份。
// 使用：资源导入、来源切换和重启恢复时对照原始对象。
// 边界：拒绝链接和特殊文件，身份只用于本机对象核验，内容仍需单独比对。

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// FileIdentity 职责：用卷号、文件编号和创建时间识别原对象，兼容已有索引和恢复记录。
// 使用：入库、重试及回滚时仅查询元数据，无需读取数据流；边界：拒绝重解析点和特殊文件，返回前立即关闭句柄。
func FileIdentity(path string) (string, error) {
	entry, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if entry.Mode()&os.ModeSymlink != 0 || (!entry.IsDir() && !entry.Mode().IsRegular()) {
		return "", fmt.Errorf("不能登记链接或特殊文件：%s", path)
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	handle, err := windows.CreateFile(name, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return "", &os.PathError{Op: "open", Path: path, Err: err}
	}
	var info windows.ByHandleFileInformation
	err = windows.GetFileInformationByHandle(handle, &info)
	if err := errors.Join(err, windows.CloseHandle(handle)); err != nil {
		return "", &os.PathError{Op: "stat", Path: path, Err: err}
	}
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DEVICE) != 0 {
		return "", fmt.Errorf("不能登记重解析点或特殊文件：%s", path)
	}
	return fmt.Sprintf("%x-%x%08x-%x", info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow, info.CreationTime.Nanoseconds()), nil
}
