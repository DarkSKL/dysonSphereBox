package market

// 文件职责：在 Windows 上预检与发布市场索引及恢复日志。
// 使用：索引预检和社区模组发布时调用；边界：只提交已校验的同卷文件。

import (
	"errors"
	"fmt"
	"os"
	"time"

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

// checkModIndexAccess 职责：在已核对的索引上预检替换权限；使用：社区模组暂存前；边界：等待后索引变化即终止。
func checkModIndexAccess(file modIndexGuard) error {
	return retryModIndexAccess(func() error {
		if err := file.verify(); err != nil {
			return err
		}
		if file.evidence.ID == "" {
			return nil
		}
		return checkIndexAccess(file.path)
	})
}

// moveModIndexFile 职责：请求同卷索引或日志移动直写磁盘；使用：发布和回滚；边界：每次尝试前复核证据，首次发布不覆盖目标。
func moveModIndexFile(source, target modIndexGuard, backups ...modIndexGuard) error {
	from, err := windows.UTF16PtrFromString(source.path)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(target.path)
	if err != nil {
		return err
	}
	flags := uint32(windows.MOVEFILE_WRITE_THROUGH)
	if target.evidence.ID != "" {
		flags |= windows.MOVEFILE_REPLACE_EXISTING
	}
	return retryModIndexAccess(func() error {
		if err := checkModIndexMove(source, target, backups); err != nil {
			return err
		}
		if err := windows.MoveFileEx(from, to, flags); err != nil {
			return &os.LinkError{Op: "rename", Old: source.path, New: target.path, Err: err}
		}
		return nil
	})
}

// retryModIndexAccess 职责：容忍 Windows 短暂占用；使用：社区索引写权限预检和同卷移动；边界：沿用 fileops 的五档退避，非占用错误直接返回。
func retryModIndexAccess(action func() error) error {
	for attempt := 0; ; attempt++ {
		err := action()
		if err == nil || attempt >= 5 || (!errors.Is(err, windows.ERROR_ACCESS_DENIED) &&
			!errors.Is(err, windows.ERROR_SHARING_VIOLATION) && !errors.Is(err, windows.ERROR_LOCK_VIOLATION)) {
			return err
		}
		time.Sleep((30 * time.Millisecond) << attempt)
	}
}
