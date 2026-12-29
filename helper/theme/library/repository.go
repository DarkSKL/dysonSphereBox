package library

// 文件职责：封装主题资源库按所有者查询与并发修改。使用：服务层传入同一事务的句柄。边界：不选择账号，不调用真实业务。

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"DysonSphereBox/helper/theme/media"
	"DysonSphereBox/helper/theme/spec"
	model "DysonSphereBox/model/theme"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ID 职责：判断本地编号或临时票据；使用：命令行和服务输入；边界：不接收路径。
var ID = regexp.MustCompile("^[0-9a-f]{32}$")

// ErrConflict 职责：标识作品已被另一窗口更新；使用：重新读取或另存；边界：不静默覆盖。
var ErrConflict = errors.New("作品已在另一窗口修改，请重新打开或另存为新作品")

// Read 职责：取指定账号的单份作品；使用：打开、复制、删除和保存等；边界：不能跨账号按编号访问。
func Read(tx *gorm.DB, owner, id string) (model.ThemeWork, error) {
	var work model.ThemeWork
	if !ID.MatchString(id) {
		return work, errors.New("主题编号无效")
	}
	res := tx.Where("owner = ? AND id = ?", owner, id).Limit(1).Find(&work)
	if res.Error != nil {
		return work, res.Error
	}
	if res.RowsAffected != 1 {
		return work, errors.New("作品不存在，请刷新主题列表")
	}
	return work, nil
}

// ReadDraft 职责：从草稿表读取编辑基线；使用：明确恢复；边界：不用正式作品替代草稿。
func ReadDraft(tx *gorm.DB, owner, id string) (File, error) {
	if !ID.MatchString(id) {
		return File{}, errors.New("草稿编号无效")
	}
	var draft model.ThemeDraft
	r := tx.Where("owner = ? AND id = ?", owner, id).Limit(1).Find(&draft)
	if r.Error != nil {
		return File{}, r.Error
	}
	if r.RowsAffected != 1 {
		return File{}, errors.New("未找到此草稿")
	}
	if _, err := spec.Parse(draft.Document); err != nil {
		return File{}, fmt.Errorf("无法读取草稿，请打开已保存的版本：%w", err)
	}
	return File{ID: id, Revision: draft.Revision, Content: draft.Document}, nil
}

// List 职责：读取作品索引、草稿列表和单一应用快照；使用：本地主题库刷新；边界：不读入非活动作品正文。
func List(tx *gorm.DB, owner string, state *State) error {
	var works []model.ThemeWork
	if err := tx.Omit("document").Where("owner = ?", owner).Order("updated_at DESC, id").Find(&works).Error; err != nil {
		return err
	}
	for _, w := range works {
		state.Works = append(state.Works, Summary{ID: w.ID, Name: w.Name, Revision: w.Revision, Imported: w.Source != "", Updated: w.UpdatedAt})
	}
	var drafts []model.ThemeDraft
	if err := tx.Omit("document").Where("owner = ?", owner).Order("updated_at DESC, id").Find(&drafts).Error; err != nil {
		return err
	}
	for _, w := range drafts {
		state.Drafts = append(state.Drafts, Summary{ID: w.ID, Name: w.Name, Revision: w.Revision, Updated: w.UpdatedAt})
	}
	var active model.ThemeSelection
	if err := tx.Where("owner = ?", owner).Limit(1).Find(&active).Error; err != nil {
		return err
	}
	if active.WorkID != "" {
		state.Applied = &File{ID: active.WorkID, Revision: active.Revision, Content: active.Document}
	}
	return nil
}

// Name 职责：核对显示名称；使用：新建和改名；边界：同名可存在，不用作身份。
func Name(text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" || len([]rune(text)) > 60 || strings.ContainsAny(text, "\r\n\x00") {
		return "", errors.New("主题名称应为 1 至 60 个字符，不能换行")
	}
	return text, nil
}

// Write 职责：新增或有条件地递增修订号；使用：服务提交已验证内容；边界：禁止以已存在的编号新建作品。
func Write(tx *gorm.DB, work *model.ThemeWork) error {
	if work.Revision == 0 {
		work.Revision = 1
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(work)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrConflict
		}
		return nil
	}
	previous := work.Revision
	current, err := Read(tx, work.Owner, work.ID)
	if err != nil {
		return err
	}
	if current.Revision != previous {
		return ErrConflict
	}
	if err = archive(tx, current); err != nil {
		return err
	}
	work.Revision++
	r := tx.Model(&model.ThemeWork{}).Where("id = ? AND owner = ? AND revision = ?", work.ID, work.Owner, previous).
		Updates(map[string]any{"revision": work.Revision, "name": work.Name, "document": work.Document, "source": work.Source})
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return ErrConflict
	}
	return nil
}

// Draft 职责：更新草稿但不改正式作品；使用：定时暂存及退出保护；边界：冲突更新必须仍归原账号所有。
func Draft(tx *gorm.DB, d *model.ThemeDraft) error {
	q := clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoUpdates: clause.AssignmentColumns([]string{"name", "document", "revision", "updated_at"}), Where: clause.Where{Exprs: []clause.Expression{clause.Eq{Column: "owner", Value: d.Owner}}}}
	result := tx.Clauses(q).Create(d)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrConflict
	}
	return nil
}

// Select 职责：保存当前实际使用的独立快照；使用：仅在用户确认切换时调用；边界：不会读取草稿。
func Select(tx *gorm.DB, work model.ThemeWork) error {
	v := model.ThemeSelection{Owner: work.Owner, WorkID: work.ID, Revision: work.Revision, Document: work.Document}
	return tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&v).Error
}

// EnsureAssets 职责：确认媒体已落入本账号的素材库；使用：保存或应用时；边界：仅接受由媒体服务分配的相对路径。
func EnsureAssets(dir string, doc spec.Document) error {
	var size int64
	for _, ref := range doc.Assets(nil) {
		if !media.IsInternal(ref) {
			return errors.New("此作品使用了未导入的外部素材，请重新选择素材")
		}
		f, err := media.OpenLocal(dir, ref)
		if err != nil {
			return fmt.Errorf("缺少素材 %s，请重新选择或导入", filepath.Base(ref))
		}
		info, err := f.Stat()
		f.Close()
		if err != nil {
			return err
		}
		size += info.Size()
		if size > media.TotalLimit {
			return errors.New("主题所用素材超过 1 GiB")
		}
	}
	return nil
}
