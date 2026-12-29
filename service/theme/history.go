package theme

// 文件职责：按账号列出和预览历史版本。使用：主窗口「我的主题」。边界：不能静默回退，确认后以新修订保存并应用。

import (
	"DysonSphereBox/core"
	"DysonSphereBox/helper/theme/access"
	"DysonSphereBox/helper/theme/library"
	"DysonSphereBox/helper/theme/media"
	"gorm.io/gorm"
)

// ListHistory 职责：按登录和作品获取历史摘要；使用：主题库更多操作；边界：不从其他账号或设计器读取。
func (s *ThemeService) ListHistory(session, id string) ([]library.Summary, error) {
	var list []library.Summary
	if s.designer || !library.ID.MatchString(id) {
		return nil, access.ErrChanged
	}
	err := core.GLOBAL.DB.Transaction(func(tx *gorm.DB) error {
		g, err := s.check(tx, session, 1)
		if err != nil {
			return err
		}
		list, err = library.History(tx, g.Owner, id)
		return err
	})
	return list, err
}

// PreviewRevision 职责：检查历史版本及媒体并签发预览；使用：确认恢复前；边界：确认时仍按打开历史时的最新版本检测并发覆盖。
func (s *ThemeService) PreviewRevision(session, id string, base, revision int64) (library.Review, error) {
	var empty library.Review
	if s.designer {
		return empty, access.ErrChanged
	}
	g, err := s.recheck(session, 1)
	if err != nil {
		return empty, err
	}
	w, err := library.Read(core.GLOBAL.DB, g.Owner, id)
	if err != nil {
		return empty, err
	}
	if w.Revision != base {
		return empty, library.ErrConflict
	}
	doc, err := library.ArchivedDocument(core.GLOBAL.DB, g.Owner, id, revision)
	if err != nil {
		return empty, err
	}
	dir := media.Directory(s.base, g.Owner)
	if err = library.EnsureAssets(dir, doc); err != nil {
		return empty, err
	}
	p := media.Existing(dir, session, doc)
	p.Target, p.Revision, p.Source = id, base, w.Source
	return s.stage(p, 1)
}
