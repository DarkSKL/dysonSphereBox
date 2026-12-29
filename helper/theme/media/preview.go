package media

// 文件职责：隔离文件预览的临时副本。使用：导入与补选缺失素材。边界：只有确认后服务才会提交作品和切换界面。

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"DysonSphereBox/helper/theme/spec"
)

// RandomID 职责：创建不含业务信息的随机标识；使用：临时目录、会话、作品与票据；边界：不替代权限验证。
func RandomID() string { var b [16]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }

// Preview 职责：固定预览时的内容；使用：显式确认或取消；边界：绝对路径仅留在后端内存。
type Preview struct {
	// ID 职责：本次预览标识；使用：确认和释放；边界：随机生成。
	ID string
	// Session 职责：绑定登录；使用：防止切号提交；边界：不可重放。
	Session string
	// Source 职责：用户选中的配置位置；使用：重新加载；边界：不回写原文件。
	Source string
	// Target 职责：目标作品；使用：重新导入；边界：首次导入为空。
	Target string
	// Revision 职责：原作品版本；使用：防止覆盖；边界：新建为零。
	Revision int64
	// Document 职责：预览文档；使用：确认使用同一份快照；边界：不再读取配置文件。
	Document spec.Document
	// Missing 职责：需要补选的原引用；使用：提示用户；边界：未补齐前不能应用。
	Missing []string
	// BackgroundOnly 职责：标识盒内快捷入口；使用：二次核验高级权益；边界：不由用户配置提供。
	BackgroundOnly bool
	dir            string
	remaining      int64
}

// Background 职责：在现有作品副本上替换背景并暂存；使用：盒内快速换背景；边界：不改变其他图层或草稿。
func Background(dir, session, filename string, doc spec.Document, page string) (*Preview, error) {
	target := map[string]any(doc)
	if page != "" {
		target = nil
		pages, _ := doc["pages"].([]any)
		for _, item := range pages {
			surface, _ := item.(map[string]any)
			if surface["id"] == page {
				target = surface
				break
			}
		}
		if target == nil {
			return nil, errors.New("要更换背景的页面不存在，请刷新作品后重试")
		}
	}
	p := &Preview{ID: RandomID(), Session: session, Document: doc, dir: dir, BackgroundOnly: true, Missing: []string{}}
	f, err := OpenLocal(filepath.Dir(filename), filepath.Base(filename))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	ref, _, err := Copy(p.Path(), f, TotalLimit)
	if err != nil {
		p.Discard()
		return nil, err
	}
	bg, ok := target["background"].(map[string]any)
	if !ok {
		bg = map[string]any{"fit": "cover"}
		target["background"] = bg
	}
	bg["source"] = ref
	delete(bg, "poster")
	// 换掉之前完全隐藏的壁纸时，预览应能看到新图。保留非零的透明度和其他页面的所有设置。
	style, _ := target["style"].(map[string]any)
	revealBackground(style, "backgroundOpacity")
	revealBackground(bg, "opacity")
	revealBackground(bg, "brightness")
	return p, nil
}

// revealBackground 职责：清除遮住新素材的零值；使用：盒内换图的副本；边界：只检查指定的数值属性。
func revealBackground(fields map[string]any, name string) {
	if number, ok := fields[name].(json.Number); ok {
		if value, err := number.Float64(); err == nil && value == 0 {
			delete(fields, name)
		}
	}
}

// Existing 职责：将同账号历史作品放入预览流程；使用：恢复前确认；边界：已经在库的媒体无需重复复制。
func Existing(dir, session string, doc spec.Document) *Preview {
	return &Preview{ID: RandomID(), Session: session, Document: doc, dir: dir, Missing: []string{}}
}

// Prepare 职责：读取 JSON 与已引用的素材；使用：手动选取、拖入或重新载入；边界：失败清理临时文件，不写作品表。
func Prepare(dir, session, filename string) (*Preview, error) {
	if !filepath.IsAbs(filename) || !strings.EqualFold(filepath.Ext(filename), ".json") {
		return nil, errors.New("请选择本地的 theme.json 配置文件")
	}
	file, err := OpenLocal(filepath.Dir(filename), filepath.Base(filename))
	if err != nil {
		return nil, fmt.Errorf("无法打开配置文件，请重新选择：%w", err)
	}
	defer file.Close()
	buf, err := io.ReadAll(io.LimitReader(file, spec.MaxBytes+1))
	if err != nil {
		return nil, err
	}
	doc, err := spec.Parse(string(buf))
	if err != nil {
		return nil, err
	}
	p := &Preview{ID: RandomID(), Session: session, Source: filename, Document: doc, dir: dir, remaining: TotalLimit, Missing: []string{}}
	refs := doc.Assets(nil)
	sort.Strings(refs)
	replacements := map[string]string{}
	for _, ref := range refs {
		f, e := OpenLocal(filepath.Dir(filename), ref)
		if os.IsNotExist(e) {
			p.Missing = append(p.Missing, ref)
			continue
		}
		if e != nil {
			p.Discard()
			return nil, fmt.Errorf("%s 不可读取：%w", ref, e)
		}
		name, n, e := Copy(p.Path(), f, p.remaining)
		f.Close()
		if e != nil {
			p.Discard()
			return nil, fmt.Errorf("%s：%w", ref, e)
		}
		p.remaining -= n
		replacements[ref] = name
	}
	p.Document.Assets(replacements)
	return p, nil
}

// Path 职责：定位隔离预览；使用：临时媒体读取；边界：仅使用服务端票据。
func (p *Preview) Path() string { return filepath.Join(p.dir, "preview", p.ID) }

// Relink 职责：补选一个缺失的素材；使用：导入向导；边界：不改用户源配置。
func (p *Preview) Relink(ref, file string) error {
	for i, key := range p.Missing {
		if key != ref {
			continue
		}
		if err := p.Document.CheckFormats(map[string]string{ref: file}); err != nil {
			return err
		}
		f, err := OpenLocal(filepath.Dir(file), filepath.Base(file))
		if err != nil {
			return err
		}
		defer f.Close()
		name, n, err := Copy(p.Path(), f, p.remaining)
		if err != nil {
			return err
		}
		p.remaining -= n
		p.Document.Assets(map[string]string{ref: name})
		p.Missing = append(p.Missing[:i], p.Missing[i+1:]...)
		return nil
	}
	return errors.New("该素材已补齐或不属于本次预览")
}

// Promote 职责：将本次预览副本移入个人素材目录；使用：显式确认后；边界：预览缺文件时不提交，写库失败可重试。
func (p *Preview) Promote() error {
	if len(p.Missing) > 0 {
		return errors.New("请先补齐缺失的素材")
	}
	refs := p.Document.Assets(nil)
	if len(refs) == 0 {
		return nil
	}
	r, err := os.OpenRoot(p.dir)
	if err != nil {
		return err
	}
	defer r.Close()
	if err = r.Mkdir("assets", 0700); err != nil && !os.IsExist(err) {
		return err
	}
	if st, e := r.Lstat("assets"); e != nil || !st.IsDir() {
		return errors.New("素材库目录异常")
	}
	for _, ref := range refs {
		if !IsInternal(ref) {
			return errors.New("预览包含未处理的素材")
		}
		from := path.Join("preview", p.ID, ref)
		st, e := r.Lstat(from)
		if os.IsNotExist(e) {
			if done, er := r.Lstat(ref); er == nil && done.Mode().IsRegular() {
				continue
			}
		}
		if e != nil || !st.Mode().IsRegular() {
			return errors.New("预览已失效，请重新导入")
		}
		// NTFS 上视频预览仍可能占用源文件。优先建同卷硬链接，取消暂存时再移除源名称。
		if linkErr := r.Link(from, ref); linkErr == nil {
			continue
		}
		if e = install(r, from, ref, st.Size()); e != nil {
			return e
		}
	}
	return nil
}

// Discard 职责：释放本次临时目录；使用：取消、提交、换号和结束进程；边界：只删除后端生成的预览目录。
func (p *Preview) Discard() {
	if p == nil || len(p.ID) != 32 {
		return
	}
	if _, err := hex.DecodeString(p.ID); err != nil {
		return
	}
	if root, err := os.OpenRoot(p.dir); err == nil {
		defer root.Close()
		_ = root.RemoveAll(filepath.Join("preview", p.ID))
	}
}

// CleanExpired 职责：回收异常退出后遗留的暂存目录；使用：打开账号库时；边界：不触碰正式素材和新近预览。
func CleanExpired(dir string) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer root.Close()
	list, err := root.Open("preview")
	if err != nil {
		return
	}
	defer list.Close()
	entries, _ := list.ReadDir(-1)
	for _, item := range entries {
		if !item.IsDir() || len(item.Name()) != 32 {
			continue
		}
		if _, err := hex.DecodeString(item.Name()); err != nil {
			continue
		}
		if st, e := item.Info(); e == nil && time.Since(st.ModTime()) > 48*time.Hour {
			_ = root.RemoveAll(filepath.Join("preview", item.Name()))
		}
	}
}
