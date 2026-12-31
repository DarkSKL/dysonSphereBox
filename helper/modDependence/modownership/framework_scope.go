package modownership

// 文件职责：按游戏根核对框架卸载保护和来源暂停状态。使用：设置页卸载及开服依赖检测。边界：只读归属证据与状态，不访问或退役备份文件。

import (
	"errors"
	"fmt"
	"path/filepath"

	"DysonSphereBox/helper/modDependence/engine/paths"
	"gorm.io/gorm"
)

// CheckFrameworkRemovalForRoot 职责：保护未恢复的来源操作及仍持有的切换备份。使用：框架卸载预检及提交事务内。边界：独立游戏根的日志不阻止卸载，无法确认范围的日志保守拦截。
func CheckFrameworkRemovalForRoot(db *gorm.DB, root string) error {
	if db == nil || !filepath.IsAbs(root) {
		return errors.New("无法核对当前游戏目录的模组备份")
	}
	journals, err := readJournals(db, preparing, pending, held)
	if err != nil {
		return err
	}
	if err := collectStatus(journals, 0, false).CheckReadyForRoot(root); err != nil {
		return err
	}
	for _, j := range journals {
		if j.status != held || !overlapPath(root, j.Root) {
			continue
		}
		switch j.Active {
		case remote:
			return fmt.Errorf("当前游戏目录仍持有来源备份（记录 %d），请先卸载接替的市场或安装器模组以恢复原件", j.id)
		case local:
			return fmt.Errorf("当前游戏目录仍持有来源备份（记录 %d），请先禁用接替的本机模组以恢复原件", j.id)
		default:
			return fmt.Errorf("当前游戏目录仍持有来源备份（记录 %d），请先完成来源恢复", j.id)
		}
	}
	return nil
}

// SourcesForRoot 职责：限定暂停状态的日志范围。使用：指定根内的开服依赖判定。边界：仍保留原始的未完成恢复保护。
func (s Status) SourcesForRoot(root string) Status {
	scoped := Status{unfinished: s.unfinished}
	for _, j := range s.journals {
		if paths.Equal(root, j.Root) {
			scoped.journals = append(scoped.journals, j)
		}
	}
	return scoped
}
