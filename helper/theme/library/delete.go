package library

// 文件职责：核对并清理主题库所选作品。使用：服务传入同一个数据库事务。边界：限定当前账号，原始文件和共享媒体不在此处删除。

import (
	"errors"

	model "DysonSphereBox/model/theme"
	"gorm.io/gorm"
)

// DeleteTarget 职责：记录用户确认删除时看到的作品状态；使用：单选和多选共用；边界：不接受账号、文件名或路径。
type DeleteTarget struct {
	// ID 职责：标识作品；使用：按登录账号查找；边界：不以可重复的名称定位。
	ID string `json:"id"`
	// Revision 职责：标识正式版本；使用：防止误删新保存的版本；边界：必须大于零。
	Revision int64 `json:"revision"`
	// DraftUpdated 职责：核对待删除草稿；使用：和列表中的更新时间比较；边界：无草稿时为零。
	DraftUpdated int64 `json:"draftUpdated"`
	// Current 职责：标记确认时正在使用的主题；使用：核对恢复默认界面的提醒；边界：不用于决定账号归属。
	Current bool `json:"current"`
}

// deleteChunk 职责：限制单次 SQL 的参数数量；使用：分段查询与删除；边界：一批仍在同一事务中提交。
const deleteChunk = 250

// DeleteChecked 职责：按当前账号逐一核对用户确认过的版本、草稿和选择；使用：服务在写事务中调用；边界：任何差异都取消整批。
func DeleteChecked(tx *gorm.DB, owner string, targets []DeleteTarget) error {
	if len(targets) == 0 {
		return errors.New("请先选择要删除的主题")
	}
	ids := make([]string, len(targets))
	expected := make(map[string]DeleteTarget, len(targets))
	for i, item := range targets {
		if _, exists := expected[item.ID]; exists || !ID.MatchString(item.ID) || item.Revision < 1 || item.DraftUpdated < 0 {
			return errors.New("选择的主题无效或重复，请重新选择")
		}
		ids[i], expected[item.ID] = item.ID, item
	}
	var current model.ThemeSelection
	if err := tx.Select("work_id").Where("owner = ?", owner).Limit(1).Find(&current).Error; err != nil {
		return err
	}
	for start := 0; start < len(ids); start += deleteChunk {
		part := ids[start:min(start+deleteChunk, len(ids))]
		var works []model.ThemeWork
		if err := tx.Select("id", "revision").Where("owner = ? AND id IN ?", owner, part).Find(&works).Error; err != nil {
			return err
		}
		if len(works) != len(part) {
			return ErrConflict
		}
		var drafts []model.ThemeDraft
		if err := tx.Select("id", "updated_at").Where("owner = ? AND id IN ?", owner, part).Find(&drafts).Error; err != nil {
			return err
		}
		updated := make(map[string]int64, len(drafts))
		for _, draft := range drafts {
			updated[draft.ID] = draft.UpdatedAt
		}
		for _, work := range works {
			item := expected[work.ID]
			if work.Revision != item.Revision || updated[work.ID] != item.DraftUpdated || (work.ID == current.WorkID) != item.Current {
				return ErrConflict
			}
		}
	}
	return DeleteRecords(tx, owner, ids)
}

// DeleteRecords 职责：清理已核验作品的正式版本、草稿、历史和应用快照；使用：兼容原单项删除和批量删除；边界：不会影响其他主题或回收媒体。
func DeleteRecords(tx *gorm.DB, owner string, ids []string) error {
	for start := 0; start < len(ids); start += deleteChunk {
		part := ids[start:min(start+deleteChunk, len(ids))]
		for _, table := range []any{&model.ThemeRevision{}, &model.ThemeSelection{}} {
			if err := tx.Where("owner = ? AND work_id IN ?", owner, part).Delete(table).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("owner = ? AND id IN ?", owner, part).Delete(&model.ThemeDraft{}).Error; err != nil {
			return err
		}
		result := tx.Where("owner = ? AND id IN ?", owner, part).Delete(&model.ThemeWork{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != int64(len(part)) {
			return ErrConflict
		}
	}
	return nil
}
