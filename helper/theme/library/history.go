package library

// 文件职责：保存有界历史版本并按原作品读取。使用：每次覆盖正式作品和用户选择恢复时。边界：保存、归档和裁剪使用同一事务。

import (
	"errors"

	"DysonSphereBox/helper/theme/spec"
	model "DysonSphereBox/model/theme"
	"gorm.io/gorm"
)

// HistoryLimit 职责：限制单件作品保留的旧版数量；使用：归档；边界：当前作品、草稿及已应用快照另行保存。
const HistoryLimit = 10

// archive 职责：在写入下一版前留存原文；使用：Write；边界：任何错误均由外层事务回滚。
func archive(tx *gorm.DB, old model.ThemeWork) error {
	version := model.ThemeRevision{Owner: old.Owner, WorkID: old.ID, Revision: old.Revision, Name: old.Name, Document: old.Document, SavedAt: old.UpdatedAt}
	if err := tx.Create(&version).Error; err != nil {
		return err
	}
	return tx.Where("owner = ? AND work_id = ? AND revision <= ?", old.Owner, old.ID, old.Revision-HistoryLimit).Delete(&model.ThemeRevision{}).Error
}

// History 职责：读取历史标题和时间；使用：主窗口作品菜单；边界：不返回正文、路径和其他账号信息。
func History(tx *gorm.DB, owner, id string) ([]Summary, error) {
	var records []model.ThemeRevision
	if err := tx.Omit("document").Where("owner = ? AND work_id = ?", owner, id).Order("revision DESC").Limit(HistoryLimit).Find(&records).Error; err != nil {
		return nil, err
	}
	list := make([]Summary, 0, len(records))
	for _, r := range records {
		list = append(list, Summary{ID: id, Revision: r.Revision, Name: r.Name, Updated: r.SavedAt})
	}
	return list, nil
}

// ArchivedDocument 职责：读取并按当前规范检查一份旧版；使用：恢复预览；边界：不能跳过所属账号和作品的核对。
func ArchivedDocument(tx *gorm.DB, owner, id string, revision int64) (spec.Document, error) {
	var record model.ThemeRevision
	res := tx.Where("owner = ? AND work_id = ? AND revision = ?", owner, id, revision).Limit(1).Find(&record)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected != 1 {
		return nil, errors.New("找不到所选的历史版本，请刷新后重试")
	}
	return spec.Parse(record.Document)
}
