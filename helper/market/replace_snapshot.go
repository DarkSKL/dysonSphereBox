package market

// 文件职责：为市场精准更新提供同卷临时回收和逆序回滚能力。
// 使用：服务层在完成新版来源校验后暂存旧归属文件或目录。
// 边界：只处理调用方明确传入的目标，不判断资源归属，也不负责索引提交。

import (
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"
)

var replaceSequence atomic.Uint64

// ReplaceSnapshot 记录被原子移走的旧目标。
// 职责：保存目标与同父目录临时路径的对应关系；使用：替换失败时恢复；边界：恢复前不得清理暂存文件。
type ReplaceSnapshot struct {
	items []replaceSnapshotItem
}

type replaceSnapshotItem struct {
	target string
	stash  string
}

// Stash 将目标原子移动到同父目录的隐藏临时路径。
// 职责：避免跨卷复制并保留原位恢复能力；使用：新版导入前调用；边界：目标不存在视为成功。
func (s *ReplaceSnapshot) Stash(target string) error {
	info, err := os.Lstat(target)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("拒绝暂存符号链接：%s", target)
	}
	seq := replaceSequence.Add(1)
	stash := filepath.Join(filepath.Dir(target), fmt.Sprintf(".dsbox-replace-%d-%s", seq+uint64(time.Now().UnixNano()), filepath.Base(target)))
	if err := os.Rename(target, stash); err != nil {
		return err
	}
	s.items = append(s.items, replaceSnapshotItem{target: target, stash: stash})
	return nil
}

// Restore 逆序恢复全部暂存目标，并清理失败导入留下的目标。
// 职责：尽力恢复完整旧状态；使用：任何新版写入失败分支；边界：返回首个错误但继续处理其它目标。
func (s *ReplaceSnapshot) Restore() error {
	var first error
	for i := len(s.items) - 1; i >= 0; i-- {
		item := s.items[i]
		if _, err := os.Lstat(item.stash); os.IsNotExist(err) {
			continue
		}
		if err := os.RemoveAll(item.target); err != nil && !os.IsNotExist(err) {
			if first == nil {
				first = err
			}
			continue
		}
		if err := os.Rename(item.stash, item.target); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// Cleanup 删除成功替换后遗留的旧目标快照。
// 职责：释放回收快照空间；使用：新版落盘并登记成功后调用；边界：不影响已恢复目标。
func (s *ReplaceSnapshot) Cleanup() error {
	var first error
	for _, item := range s.items {
		if err := os.RemoveAll(item.stash); err != nil && !os.IsNotExist(err) && first == nil {
			first = err
		}
	}
	s.items = nil
	return first
}
