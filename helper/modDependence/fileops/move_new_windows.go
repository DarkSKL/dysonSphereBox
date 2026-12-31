package fileops

// 文件职责：Windows 同卷移动时容忍短暂的目录或文件句柄占用。
// 使用：MoveNew 调用，复用 PublishNew 的无覆盖移动；边界：不重试路径错误、已存在或跨卷等失败。

import (
	"errors"
	"fmt"
	"time"

	"golang.org/x/sys/windows"
)

// moveNew 职责：在系统拒绝访问或共享、锁冲突时有限重试；使用：首次失败后依次等待 30、60、120、240 和 480 毫秒。
// 边界：每次重新核验源身份和目标空位，最终以 MoveFileEx 的无覆盖结果为准。
func moveNew(source, target string) error {
	original, err := FileIdentity(source)
	if err != nil {
		return err
	}
	for attempt := 0; ; attempt++ {
		if attempt > 0 {
			current, err := FileIdentity(source)
			if err != nil {
				return err
			}
			if current != original {
				return fmt.Errorf("移动期间源对象已被替换，已停止操作: %s", source)
			}
		}
		if err := checkMoveTarget(target); err != nil {
			return err
		}
		err := PublishNew(source, target)
		if err == nil || attempt >= 5 || (!errors.Is(err, windows.ERROR_ACCESS_DENIED) &&
			!errors.Is(err, windows.ERROR_SHARING_VIOLATION) && !errors.Is(err, windows.ERROR_LOCK_VIOLATION)) {
			return err
		}
		time.Sleep((30 * time.Millisecond) << attempt)
	}
}
