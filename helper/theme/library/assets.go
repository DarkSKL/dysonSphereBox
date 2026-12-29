package library

// 文件职责：登记受管副本和回收长期闲置的媒体。使用：导入、选图、登录。边界：只处理已登记的本账号内容编号，不递归清理用户目录。

import (
	"errors"
	"os"
	"time"

	"DysonSphereBox/helper/theme/media"
	model "DysonSphereBox/model/theme"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// RememberAssets 职责：记录从用户文件复制的媒体；使用：正式导入与编辑器选择；边界：未经过内容编号处理的路径不进入回收队列。
func RememberAssets(tx *gorm.DB, owner string, refs []string) error {
	if len(refs) == 0 {
		return nil
	}
	records := make([]model.ThemeAsset, 0, len(refs))
	for _, ref := range refs {
		if !media.IsInternal(ref) {
			return errors.New("无效的本机素材编号")
		}
		records = append(records, model.ThemeAsset{Owner: owner, Ref: ref})
	}
	return tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&records).Error
}

// CanDisplay 职责：校验盒子媒体地址指向的作品仍在此账号下；使用：读取正式作品或已应用快照。
// 边界：两者可以有不同的背景。按作品主键限定查询，作品一旦删除，原地址立即失效，无需等待磁盘回收。
func CanDisplay(db *gorm.DB, owner, work, ref string) bool {
	if !ID.MatchString(work) || !media.IsInternal(ref) {
		return false
	}
	var n int64
	if db.Model(&model.ThemeSelection{}).Where("owner = ? AND work_id = ? AND instr(document, ?) > 0", owner, work, ref).Count(&n).Error != nil {
		return false
	}
	return n > 0 || db.Model(&model.ThemeWork{}).Where("owner = ? AND id = ? AND instr(document, ?) > 0", owner, work, ref).Count(&n).Error == nil && n > 0
}

// used 职责：在持久层核对所有可恢复的引用；使用：回收时；边界：受管名仅含 ASCII 且经过 Go JSON 规范化，在纯文本中出现也保守保留。
func used(tx *gorm.DB, owner, ref string) (bool, error) {
	for _, table := range []any{&model.ThemeWork{}, &model.ThemeRevision{}, &model.ThemeDraft{}, &model.ThemeSelection{}} {
		var count int64
		if err := tx.Model(table).Where("owner = ? AND instr(document, ?) > 0", owner, ref).Count(&count).Error; err != nil {
			return true, err
		}
		if count > 0 {
			return true, nil
		}
	}
	return false, nil
}

// Reclaim 职责：小批量清理一周以上未导入且无引用的副本；使用：主程序在打开账号时运行；边界：数据库和文件系统异常时保留记录，重试留到下次。
func Reclaim(db *gorm.DB, owner, dir string, now time.Time) error {
	var candidates []model.ThemeAsset
	before := now.Add(-7 * 24 * time.Hour).UnixMilli()
	if err := db.Where("owner = ? AND updated_at < ?", owner, before).Order("updated_at").Limit(16).Find(&candidates).Error; err != nil {
		return err
	}
	for _, item := range candidates {
		if !media.IsInternal(item.Ref) {
			continue
		}
		if err := db.Transaction(func(tx *gorm.DB) error {
			// 先获取短写事务，防止另一个进程此时重新选用同一文件。
			r := tx.Model(&model.ThemeAsset{}).Where("owner = ? AND ref = ? AND updated_at = ?", owner, item.Ref, item.UpdatedAt).
				Update("updated_at", now.UnixMilli())
			if r.Error != nil || r.RowsAffected == 0 {
				return r.Error
			}
			keep, err := used(tx, owner, item.Ref)
			if err != nil || keep {
				return err
			}
			if err = media.RemoveCopy(dir, item.Ref); err != nil && !os.IsNotExist(err) {
				return err
			}
			return tx.Where("owner = ? AND ref = ?", owner, item.Ref).Delete(&model.ThemeAsset{}).Error
		}); err != nil {
			return err
		}
	}
	return nil
}
