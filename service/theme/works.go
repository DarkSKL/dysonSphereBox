package theme

// 文件职责：组织本机作品的读取、选择、复制、保存与恢复。使用：主题库和独立设计器。边界：正式版本、草稿及应用快照分别维护，所有权由 Go 会话决定。

import (
	"errors"
	"strings"

	"DysonSphereBox/core"
	"DysonSphereBox/helper/theme/access"
	"DysonSphereBox/helper/theme/library"
	"DysonSphereBox/helper/theme/media"
	"DysonSphereBox/helper/theme/spec"
	model "DysonSphereBox/model/theme"
	"gorm.io/gorm"
)

// OpenWork 职责：按当前登录读取指定已保存版本或草稿；使用：主题库预览和设计器恢复；边界：草稿限定已核验的独立窗口。
func (s *ThemeService) OpenWork(session, id string, draft bool) (library.File, error) {
	var result library.File
	err := core.GLOBAL.DB.Transaction(func(tx *gorm.DB) error {
		g, e := s.check(tx, session, 1)
		if e != nil {
			return e
		}
		if draft {
			if !s.designer {
				return access.ErrChanged
			}
			result, e = library.ReadDraft(tx, g.Owner, id)
			return e
		}
		w, e := library.Read(tx, g.Owner, id)
		if e != nil {
			return e
		}
		if _, e = spec.Parse(w.Document); e != nil {
			return e
		}
		result = library.File{ID: w.ID, Revision: w.Revision, Content: w.Document}
		return nil
	})
	return result, err
}

// Manage 职责：管理个人主题和当前选择；使用：盒子主题列表；边界：无网只允许使用或恢复，不能用管理操作写入任意配置。
// 逻辑流：1. 复核会话及操作类型 => 2. 在同一事务核对修订号并变更 => 3. 提交后记录结果。
func (s *ThemeService) Manage(session, action, id, name string, revision int64) (string, error) {
	if s.designer {
		return "", errors.New("请回到盒子中的「我的主题」管理已保存作品")
	}
	titles := map[string]string{"create": "新建个人主题", "copy": "复制个人主题", "rename": "修改主题名称", "delete": "删除个人主题", "apply": "切换个人主题", "reset": "恢复官方默认界面"}
	if titles[action] == "" {
		return "", errors.New("不支持的主题操作")
	}
	var err error
	if action != "apply" && action != "reset" {
		if _, err = s.recheck(session, 1); err != nil {
			return "", err
		}
	}
	if action == "copy" || action == "rename" || action == "create" {
		if name, err = library.Name(name); err != nil {
			return "", err
		}
	}
	saved := id
	err = core.GLOBAL.DB.Transaction(func(tx *gorm.DB) error {
		g, e := s.check(tx, session, 1)
		if e != nil {
			return e
		}
		if action == "reset" {
			return tx.Where("owner = ?", g.Owner).Delete(&model.ThemeSelection{}).Error
		}
		if action == "create" {
			saved = media.RandomID()
			return library.Write(tx, &model.ThemeWork{ID: saved, Owner: g.Owner, Name: name, Document: spec.Document{"version": 1, "name": name}.JSON()})
		}
		w, e := library.Read(tx, g.Owner, id)
		if e != nil {
			return e
		}
		if w.Revision != revision {
			return library.ErrConflict
		}
		if action == "delete" {
			return library.DeleteRecords(tx, g.Owner, []string{id})
		}
		doc, e := spec.Parse(w.Document)
		if e != nil {
			return e
		}
		if action == "apply" {
			return library.Select(tx, w)
		}
		if action == "copy" {
			w.ID, w.Revision, w.Source = media.RandomID(), 0, ""
			saved = w.ID
		}
		doc["name"] = name
		w.Name, w.Document = name, doc.JSON()
		if e = library.Write(tx, &w); e != nil {
			return e
		}
		if action == "rename" {
			// 只给同一修订的已应用快照同步名称，不能带入刚保存但尚未应用的布局。
			return tx.Model(&model.ThemeSelection{}).Where("owner = ? AND work_id = ? AND revision = ?", g.Owner, id, revision).
				Updates(map[string]any{"document": w.Document, "revision": w.Revision}).Error
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	library.Record(action, titles[action], saved, revision)
	return saved, nil
}

// DeleteWorks 职责：按确认清单删除一套或多套主题；使用：盒子主题库确认弹窗；边界：在线复核一次，整批成功才提交，设计器不能删除正式作品。
func (s *ThemeService) DeleteWorks(session string, targets []library.DeleteTarget) error {
	if s.designer {
		return errors.New("请回到盒子中的「我的主题」管理已保存作品")
	}
	if _, err := s.recheck(session, 1); err != nil {
		return err
	}
	err := core.GLOBAL.DB.Transaction(func(tx *gorm.DB) error {
		g, err := s.check(tx, session, 1)
		if err != nil {
			return err
		}
		return library.DeleteChecked(tx, g.Owner, targets)
	})
	if errors.Is(err, library.ErrConflict) {
		return errors.New("所选主题、草稿或使用状态已变化，本次没有删除任何主题。请核对列表后重新选择")
	}
	if err != nil {
		return err
	}
	library.RecordDeletion(targets)
	return nil
}

// SaveDraft 职责：将设计现场暂存到原登录的草稿；使用：编辑、关窗、掉线及退出时；边界：只信任本进程在线核验过的固定归属，绝不转存给新账号或改变正式版本。
func (s *ThemeService) SaveDraft(session, id string, base int64, content string) error {
	if !s.designer || session == "" || !library.ID.MatchString(id) || base < 0 {
		return access.ErrChanged
	}
	doc, err := spec.Parse(content)
	if err != nil {
		return err
	}
	for _, ref := range doc.Assets(nil) {
		if !media.IsInternal(ref) {
			return errors.New("草稿中的图片或视频尚未导入")
		}
	}
	return core.GLOBAL.DB.Transaction(func(tx *gorm.DB) error {
		g, err := s.draftOwner(tx, session)
		if err != nil {
			return err
		}
		d := model.ThemeDraft{ID: id, Owner: g.Owner, Name: doc.Title(), Revision: base, Document: doc.JSON()}
		if base > 0 {
			if _, e := library.Read(tx, g.Owner, id); e != nil {
				return errors.New("原作品已删除，可将当前内容另存为新作品")
			}
		}
		return library.Draft(tx, &d)
	})
}

// SaveDesign 职责：在线核验后提交独立设计器中的正式作品；使用：保存和另存为；边界：不应用、不导出，不接受未托管素材。
func (s *ThemeService) SaveDesign(session, id string, base int64, content string) (library.File, error) {
	var saved library.File
	if !s.designer || !library.ID.MatchString(id) || base < 0 {
		return saved, access.ErrChanged
	}
	g, err := s.recheck(session, 2)
	if err != nil {
		return saved, err
	}
	doc, err := spec.Parse(content)
	if err != nil {
		return saved, err
	}
	name, err := library.Name(doc.Title())
	if err != nil {
		return saved, err
	}
	doc["name"] = name
	if err = library.EnsureAssets(media.Directory(s.base, g.Owner), doc); err != nil {
		return saved, err
	}
	w := model.ThemeWork{ID: id, Owner: g.Owner, Name: name, Document: doc.JSON(), Revision: base}
	err = core.GLOBAL.DB.Transaction(func(tx *gorm.DB) error {
		if _, e := s.check(tx, session, 2); e != nil {
			return e
		}
		if base > 0 {
			current, e := library.Read(tx, g.Owner, id)
			if e != nil {
				return e
			}
			w.Source = current.Source
		}
		if e := library.Write(tx, &w); e != nil {
			return e
		}
		return tx.Where("owner = ? AND id = ?", g.Owner, id).Delete(&model.ThemeDraft{}).Error
	})
	if err != nil {
		return saved, err
	}
	library.Record("save", "保存个人主题", id, w.Revision)
	return library.File{ID: id, Revision: w.Revision, Content: w.Document}, nil
}

// RemoveDraft 职责：放弃本账号未提交的草稿；使用：用户确认后；边界：保留已保存及上次应用的作品。
func (s *ThemeService) RemoveDraft(session, id string) error {
	if !s.designer || strings.TrimSpace(id) == "" {
		return access.ErrChanged
	}
	return core.GLOBAL.DB.Transaction(func(tx *gorm.DB) error {
		g, err := s.check(tx, session, 2)
		if err != nil {
			return err
		}
		return tx.Where("owner = ? AND id = ?", g.Owner, id).Delete(&model.ThemeDraft{}).Error
	})
}
