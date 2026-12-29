package theme

// 文件职责：组织本地主题导入，确保预览、取消与确认提交相互隔离。使用：盒内主题库与独立设计器的素材选择。边界：不向源文件写入，不在预览阶段切换主题。

import (
	"errors"
	"os"
	"strings"

	"DysonSphereBox/core"
	"DysonSphereBox/helper/theme/access"
	"DysonSphereBox/helper/theme/library"
	"DysonSphereBox/helper/theme/media"
	"DysonSphereBox/helper/theme/spec"
	model "DysonSphereBox/model/theme"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"gorm.io/gorm"
)

// choose 职责：通过宿主选择本地主题或媒体；使用：未拖入文件或手动补选；边界：空路径代表取消，不读取剪贴板。
func (s *ThemeService) choose(config bool) (string, error) {
	if s.picker != nil {
		return s.picker(config)
	}
	opts := runtime.OpenDialogOptions{Title: "选择本地图片或动态背景", Filters: []runtime.FileFilter{{DisplayName: "本地图片、动图或 MP4", Pattern: "*.jpg;*.jpeg;*.png;*.webp;*.gif;*.mp4"}}}
	if config {
		opts = runtime.OpenDialogOptions{Title: "选择主题配置文件", Filters: []runtime.FileFilter{{DisplayName: "主题配置（JSON）", Pattern: "*.json"}}}
	}
	return runtime.OpenFileDialog(core.GLOBAL.RuntimeContext, opts)
}

// review 职责：交付预览只读副本；使用：暂存互斥锁内；边界：不向前端暴露绝对源路径。
func (s *ThemeService) review() library.Review {
	p := s.pending
	return library.Review{Ticket: p.ID, Content: p.Document.JSON(), Missing: append([]string{}, p.Missing...)}
}

// PreviewImport 职责：暂存本次选择的 JSON 和媒体；使用：文件选择、拖入或重新载入；边界：不写主题库及应用记录，不接受前端提交的权限。
func (s *ThemeService) PreviewImport(session, filename, target string, revision int64) (library.Review, error) {
	var empty library.Review
	if s.designer {
		return empty, access.ErrChanged
	}
	g, err := s.recheck(session, 1)
	if err != nil {
		return empty, err
	}
	if target != "" {
		w, e := library.Read(core.GLOBAL.DB, g.Owner, target)
		if e != nil {
			return empty, e
		}
		if w.Revision != revision {
			return empty, library.ErrConflict
		}
		if filename == "" && w.Source != "" {
			if _, e = os.Stat(w.Source); e == nil {
				filename = w.Source
			}
		}
	} else {
		revision = 0
	}
	if filename == "" {
		filename, err = s.choose(true)
		if err != nil || filename == "" {
			return empty, err
		}
	}
	p, err := media.Prepare(media.Directory(s.base, g.Owner), session, filename)
	if err != nil {
		return empty, err
	}
	p.Target, p.Revision = target, revision
	return s.stage(p, 1)
}

// stage 职责：在准备耗时的媒体后再次确认本机授权；使用：文件、快捷背景和历史版本；边界：只保留最新一张预览票据。
func (s *ThemeService) stage(p *media.Preview, level int64) (library.Review, error) {
	s.reviewMu.Lock()
	defer s.reviewMu.Unlock()
	if _, err := s.check(core.GLOBAL.DB, p.Session, level); err != nil {
		p.Discard()
		return library.Review{}, err
	}
	s.pending.Discard()
	s.pending = p
	return s.review(), nil
}

// Relink 职责：为本次预览补选缺失素材；使用：预览界面逐个补齐；边界：取消选择仍保留原预览。
func (s *ThemeService) Relink(session, ticket, ref string) (library.Review, error) {
	var result library.Review
	if _, err := s.check(core.GLOBAL.DB, session, 1); err != nil {
		return result, err
	}
	file, err := s.choose(false)
	if err != nil {
		return result, err
	}
	s.reviewMu.Lock()
	defer s.reviewMu.Unlock()
	p := s.pending
	if p == nil || p.Session != session || p.ID != ticket {
		return result, errors.New("预览已失效，请重新导入")
	}
	if _, err = s.check(core.GLOBAL.DB, session, 1); err != nil {
		return result, err
	}
	if file != "" {
		if err = p.Relink(ref, file); err != nil {
			return result, err
		}
	}
	return s.review(), nil
}

// CancelImport 职责：丢弃本次预览；使用：关闭向导或主动取消；边界：旧票据不能取消另一预览。
func (s *ThemeService) CancelImport(session, ticket string) {
	s.reviewMu.Lock()
	defer s.reviewMu.Unlock()
	if p := s.pending; p != nil && p.ID == ticket && p.Session == session {
		p.Discard()
		s.pending = nil
	}
}

// ConfirmImport 职责：将已预览的那份内容写为作品并设为当前主题；使用：用户明确点击确认应用；边界：不重新读取原始文件，重复确认无效。
// 逻辑流：1. 核验身份与预览票据 => 2. 确认版本并安装副本 => 3. 同一事务提交作品与快照 => 4. 释放预览。
func (s *ThemeService) ConfirmImport(session, ticket string) (string, error) {
	if s.designer {
		return "", access.ErrChanged
	}
	g, err := s.recheck(session, 1)
	if err != nil {
		return "", err
	}
	s.reviewMu.Lock()
	defer s.reviewMu.Unlock()
	p := s.pending
	if p == nil || p.ID != ticket || p.Session != session {
		return "", errors.New("预览已过期，请重新选择配置文件")
	}
	if p.BackgroundOnly && g.Level < 2 {
		return "", access.ErrChanged
	}
	name, err := library.Name(p.Document.Title())
	if err != nil {
		return "", err
	}
	p.Document["name"] = name
	work := model.ThemeWork{Owner: g.Owner, ID: p.Target, Revision: p.Revision, Name: name, Document: p.Document.JSON(), Source: p.Source}
	if work.ID == "" {
		work.ID = media.RandomID()
	}
	if _, err = spec.Parse(work.Document); err != nil {
		return "", err
	}
	if err = s.installMedia(p); err != nil {
		return "", err
	}
	if err = library.EnsureAssets(media.Directory(s.base, g.Owner), p.Document); err != nil {
		return "", err
	}
	err = core.GLOBAL.DB.Transaction(func(tx *gorm.DB) error {
		actual, e := s.check(tx, session, 1)
		if e != nil {
			return e
		}
		if p.BackgroundOnly && actual.Level < 2 {
			return access.ErrChanged
		}
		if e = library.Write(tx, &work); e != nil {
			return e
		}
		return library.Select(tx, work)
	})
	if err != nil {
		return "", err
	}
	p.Discard()
	s.pending = nil
	library.Record("import", "确认并应用个人主题", work.ID, work.Revision)
	return work.ID, nil
}

// installMedia 职责：在落入正式目录之前登记素材归属；使用：用户确认预览或设计器明确选图时；边界：不在写事务中读写大文件。
// 说明：已冲突的作品直接返回。登记后如果进程异常退出、其他窗口又提交了新版本，闲置副本仍可在宽限期过后按引用回收。
func (s *ThemeService) installMedia(p *media.Preview) error {
	if len(p.Missing) != 0 {
		return errors.New("请先补齐缺失的素材")
	}
	refs := p.Document.Assets(nil)
	if len(refs) == 0 {
		return nil
	}
	level := int64(1)
	if p.BackgroundOnly || s.designer {
		level = 2
	}
	err := core.GLOBAL.DB.Transaction(func(tx *gorm.DB) error {
		g, e := s.check(tx, p.Session, level)
		if e != nil {
			return e
		}
		if p.Target != "" {
			w, e := library.Read(tx, g.Owner, p.Target)
			if e != nil {
				return e
			}
			if w.Revision != p.Revision {
				return library.ErrConflict
			}
		}
		return library.RememberAssets(tx, g.Owner, refs)
	})
	if err != nil {
		return err
	}
	return p.Promote()
}

// PickAsset 职责：为独立设计器选择本机媒体副本；使用：图片和背景属性面板；边界：不写正式作品，不接受外部路径。
func (s *ThemeService) PickAsset(session string) (string, error) {
	if !s.designer {
		return "", access.ErrChanged
	}
	g, err := s.recheck(session, 2)
	if err != nil {
		return "", err
	}
	file, err := s.choose(false)
	if err != nil || file == "" {
		return "", err
	}
	if _, err = s.check(core.GLOBAL.DB, session, 2); err != nil {
		return "", err
	}
	p, err := media.Background(media.Directory(s.base, g.Owner), session, file, spec.Document{}, "")
	if err != nil {
		return "", err
	}
	defer p.Discard()
	if err = s.installMedia(p); err != nil {
		return "", err
	}
	if _, err = s.check(core.GLOBAL.DB, session, 2); err != nil {
		return "", err
	}
	refs := p.Document.Assets(nil)
	if len(refs) != 1 {
		return "", errors.New("无法定位刚才选取的素材，请重新选择")
	}
	return refs[0], nil
}

// PreviewBackground 职责：从盒内快捷更换一套作品的背景；使用：第二档用户；边界：只改背景引用，保留所有其他布局，仍需确认应用。
func (s *ThemeService) PreviewBackground(session, id string, revision int64, page string) (library.Review, error) {
	var empty library.Review
	if s.designer {
		return empty, access.ErrChanged
	}
	g, err := s.recheck(session, 2)
	if err != nil {
		return empty, err
	}
	doc := spec.Document{"version": 1, "name": "我的背景"}
	var source string
	if id != "" {
		w, e := library.Read(core.GLOBAL.DB, g.Owner, id)
		if e != nil {
			return empty, e
		}
		if w.Revision != revision {
			return empty, library.ErrConflict
		}
		doc, err = spec.Parse(w.Document)
		if err != nil {
			return empty, err
		}
		source = w.Source
	} else {
		revision = 0
	}
	file, err := s.choose(false)
	if err != nil || strings.TrimSpace(file) == "" {
		return empty, err
	}
	p, err := media.Background(media.Directory(s.base, g.Owner), session, file, doc, page)
	if err != nil {
		return empty, err
	}
	p.Target, p.Revision, p.Source = id, revision, source
	return s.stage(p, 2)
}
