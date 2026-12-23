package tree

// 文件职责：采集、验证和回收有身份与内容证据的普通文件树。
// 使用：框架、本机模组库等文件事务的暂存、回滚与启动恢复。
// 边界：只处理指定树，不跟随链接，不删除证据之外的对象。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"DysonSphereBox/helper/modDependence/fileops"
)

// Entry 职责：保存单个普通文件或目录的证据；使用：文件事务登记与恢复；边界：使用 Go 原生相对路径，根为点。
type Entry struct {
	// Relative 职责：定位树内对象；使用：比较和回收；边界：不能是绝对路径或上跳路径。
	Relative string `json:"relative"`
	// ID 职责：记录本机对象身份；使用：发现同名替换；边界：身份不替代内容校验。
	ID string `json:"id"`
	// Digest 职责：记录普通文件 SHA-256；使用：识别同一对象的内容变化；边界：目录为空。
	Digest string `json:"digest,omitempty"`
	// Dir 职责：确认该对象是目录；使用：核对类型和逐项回收；边界：不承认目录链接。
	Dir bool `json:"dir,omitempty"`
}

// scope 职责：以真实树父目录为删除与读取锚点；使用：采集和同一次逐项删除；边界：锚点身份变化时停止。
type scope struct {
	root, parent, base, id string
	anchor                 *os.Root
}

// Capture 职责：按稳定遍历顺序采集指定文件或目录；使用：操作前登记证据；边界：目标不存在返回 nil，读取期间发现替换即失败。
func Capture(ctx context.Context, root string) ([]Entry, error) {
	s, err := open(root)
	if err != nil || s == nil {
		return nil, err
	}
	defer s.anchor.Close()
	return s.capture(ctx)
}

// Valid 职责：校验证据的路径、对象类型和树层级；使用：处理历史记录前；边界：不读磁盘，空证据表示目标应不存在。
func Valid(expected []Entry) bool {
	if len(expected) == 0 {
		return true
	}
	if expected[0].Relative != "." {
		return false
	}
	seen := map[string]bool{}
	for _, item := range expected {
		if item.ID == "" || !filepath.IsLocal(item.Relative) || filepath.Clean(item.Relative) != item.Relative {
			return false
		}
		for _, part := range strings.Split(filepath.ToSlash(item.Relative), "/") {
			if part != "." && (strings.TrimRight(part, ". ") != part || strings.ContainsAny(part, ":\\\x00")) {
				return false
			}
		}
		if item.Dir {
			if item.Digest != "" {
				return false
			}
		} else if digest, err := hex.DecodeString(item.Digest); err != nil || len(digest) != sha256.Size {
			return false
		}
		name := pathKey(item.Relative)
		if _, duplicate := seen[name]; duplicate || (name != "." && !seen[filepath.Dir(name)]) {
			return false
		}
		seen[name] = item.Dir
	}
	return true
}

// Verify 职责：返回当前树与证据核对后的实际清单；使用：移动前或启动恢复；边界：partial 只允许条目已被移除，拒绝任何新增或变化对象。
func Verify(ctx context.Context, root string, expected []Entry, partial bool) ([]Entry, error) {
	actual, err := Capture(ctx, root)
	if err != nil {
		return nil, err
	}
	if err := compare(root, actual, expected, partial); err != nil {
		return nil, err
	}
	return actual, nil
}

// RemoveVerified 职责：用同一个锚点校验并逆序删除已证实的对象；使用：提交后清理与重试；边界：逐项复验父目录身份、文件摘要和对象身份，不递归删除陌生文件。
func RemoveVerified(root string, expected []Entry) error {
	if !Valid(expected) {
		return fmt.Errorf("文件树清理证据无效: %s", root)
	}
	s, err := open(root)
	if err != nil || s == nil {
		return err
	}
	defer s.anchor.Close()
	ctx := context.Background()
	actual, err := s.capture(ctx)
	if err != nil {
		return err
	}
	if err := compare(root, actual, expected, true); err != nil {
		return err
	}
	known := index(actual)
	for i := len(actual) - 1; i >= 0; i-- {
		item := actual[i]
		if err := s.remove(ctx, item, known); err != nil {
			return err
		}
	}
	return nil
}

// open 职责：固定受控树的真实父目录对象；使用：公开读和删除入口；边界：不经过父目录链接或替换的对象。
func open(root string) (*scope, error) {
	root = filepath.Clean(root)
	parent := filepath.Dir(root)
	if !filepath.IsAbs(root) || parent == root {
		return nil, fmt.Errorf("需要绝对的非卷根文件树路径: %s", root)
	}
	if _, err := os.Lstat(root); os.IsNotExist(err) {
		return nil, checkMissingParents(parent)
	} else if err != nil {
		return nil, err
	}
	if err := checkRealParent(parent); err != nil {
		return nil, err
	}
	id, err := fileops.FileIdentity(parent)
	if err != nil {
		return nil, err
	}
	anchor, err := os.OpenRoot(parent)
	if err != nil {
		return nil, err
	}
	s := &scope{root: root, parent: parent, base: filepath.Base(root), id: id, anchor: anchor}
	if err := s.checkAnchor(); err != nil {
		_ = anchor.Close()
		return nil, err
	}
	return s, nil
}

// checkMissingParents 职责：区分真正的空路径和链接之后的空路径；使用：采集缺失目标时；边界：允许创建尚不存在的普通父目录。
func checkMissingParents(parent string) error {
	for dir := parent; ; dir = filepath.Dir(dir) {
		info, err := os.Lstat(dir)
		if err == nil {
			if !info.IsDir() || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
				return fmt.Errorf("文件树父路径并非普通目录: %s", dir)
			}
			return checkRealParent(dir)
		}
		if !os.IsNotExist(err) || filepath.Dir(dir) == dir {
			return err
		}
	}
}

// checkRealParent 职责：核验父目录的实际坐标；使用：打开已有目标或确认目标缺失；边界：目录联接不视为原坐标。
func checkRealParent(parent string) error {
	real, err := filepath.EvalSymlinks(parent)
	if err != nil || pathKey(real) != pathKey(parent) {
		return fmt.Errorf("文件树父路径经过链接或已经变化: %s", parent)
	}
	return nil
}

// capture 职责：读取锚点内的稳定树快照；使用：采集、核验和清理预检；边界：目录一旦被替换，后续子项读取会被中止。
func (s *scope) capture(ctx context.Context) ([]Entry, error) {
	if _, _, err := s.identity(s.base); err != nil {
		return nil, err
	}
	var entries []Entry
	known := map[string]Entry{}
	err := fs.WalkDir(s.anchor.FS(), filepath.ToSlash(s.base), func(path string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(s.base, filepath.FromSlash(path))
		if err != nil {
			return err
		}
		if err := s.checkParents(rel, known); err != nil {
			return err
		}
		item, err := s.read(ctx, rel)
		if err != nil {
			return err
		}
		if err := s.checkParents(rel, known); err != nil {
			return err
		}
		known[item.Relative] = item
		entries = append(entries, item)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !Valid(entries) {
		return nil, fmt.Errorf("文件树包含无法验证的路径: %s", s.root)
	}
	return entries, nil
}

// read 职责：通过固定目录读取当前对象和内容摘要；使用：采集与删除前复验；边界：摘要前后对象身份必须一致。
func (s *scope) read(ctx context.Context, relative string) (Entry, error) {
	if ctx.Err() != nil {
		return Entry{}, fileops.ErrInstallCancelled
	}
	name := filepath.Join(s.base, relative)
	item, info, err := s.identity(name)
	if err != nil {
		return Entry{}, err
	}
	item.Relative = relative
	if !item.Dir {
		file, err := s.anchor.Open(name)
		if err != nil {
			return Entry{}, err
		}
		defer file.Close()
		opened, err := file.Stat()
		if err != nil || !os.SameFile(info, opened) {
			return Entry{}, fmt.Errorf("文件树对象在打开时已变化: %s", filepath.Join(s.parent, name))
		}
		hash := sha256.New()
		if _, err := io.Copy(hash, checkedReader{ctx, file}); err != nil {
			return Entry{}, err
		}
		item.Digest = hex.EncodeToString(hash.Sum(nil))
	}
	after, _, err := s.identity(name)
	if err != nil || item.ID != after.ID || item.Dir != after.Dir {
		return Entry{}, fmt.Errorf("文件树对象在读取期间已变化: %s", filepath.Join(s.parent, name))
	}
	return item, nil
}

// checkedReader 职责：在读取摘要的过程中响应取消；使用：大文件快照；边界：只包装已固定的文件句柄。
type checkedReader struct {
	ctx context.Context
	io.Reader
}

// Read 职责：为分块内容读取加入取消检查；使用：SHA-256 流式读取；边界：取消后不再读取磁盘。
func (r checkedReader) Read(p []byte) (int, error) {
	if r.ctx.Err() != nil {
		return 0, fileops.ErrInstallCancelled
	}
	return r.Reader.Read(p)
}

// identity 职责：核对普通路径对象和锚点对象是一份；使用：读取、父目录检查和逐项删除；边界：拒绝重解析点或脱离锚点的路径。
func (s *scope) identity(name string) (Entry, os.FileInfo, error) {
	full := filepath.Join(s.parent, name)
	id, err := fileops.FileIdentity(full)
	if err != nil {
		return Entry{}, nil, err
	}
	target, err := os.Lstat(full)
	if err != nil {
		return Entry{}, nil, err
	}
	anchored, err := s.anchor.Lstat(name)
	if err != nil || !os.SameFile(target, anchored) || (!anchored.IsDir() && !anchored.Mode().IsRegular()) {
		return Entry{}, nil, fmt.Errorf("文件树路径与固定目录中的对象不一致: %s", full)
	}
	return Entry{ID: id, Dir: anchored.IsDir()}, anchored, nil
}

// checkAnchor 职责：确认当前父目录仍是打开时的对象；使用：读写入口的复核；边界：拒绝父目录替换或重解析。
func (s *scope) checkAnchor() error {
	item, _, err := s.identity(".")
	if err != nil || item.ID != s.id || !item.Dir {
		return fmt.Errorf("文件树父目录已变化: %s", s.parent)
	}
	return nil
}

// checkParents 职责：逐层对照已登记目录身份；使用：扫描、摘要与删除前后；边界：不通过掉包的父目录处理子文件。
func (s *scope) checkParents(relative string, known map[string]Entry) error {
	if err := s.checkAnchor(); err != nil || relative == "." {
		return err
	}
	for dir := filepath.Dir(relative); ; dir = filepath.Dir(dir) {
		item, _, err := s.identity(filepath.Join(s.base, dir))
		if err != nil || !item.Dir || item.ID != known[dir].ID {
			return fmt.Errorf("文件树中的目录已变化: %s", filepath.Join(s.root, dir))
		}
		if dir == "." {
			return nil
		}
	}
}

// remove 职责：用固定父目录句柄删除已逐项复验的对象；使用：逆序清理；边界：新增子对象会阻止移除非空目录。
func (s *scope) remove(ctx context.Context, item Entry, known map[string]Entry) error {
	if err := s.checkParents(item.Relative, known); err != nil {
		return err
	}
	current, err := s.read(ctx, item.Relative)
	if err != nil || current != item {
		return fmt.Errorf("回收前文件树对象已经变化: %s", filepath.Join(s.root, item.Relative))
	}
	name := filepath.Join(s.base, item.Relative)
	parentName := filepath.Dir(name)
	parent, err := s.anchor.OpenRoot(parentName)
	if err != nil {
		return err
	}
	defer parent.Close()
	if err := s.checkParents(item.Relative, known); err != nil {
		return err
	}
	_, currentParent, err := s.identity(parentName)
	opened, openErr := parent.Stat(".")
	if err != nil || openErr != nil || !os.SameFile(currentParent, opened) {
		return fmt.Errorf("回收前文件树父目录已经变化: %s", filepath.Join(s.parent, parentName))
	}
	currentID, target, err := s.identity(name)
	base := filepath.Base(name)
	pinned, pinnedErr := parent.Lstat(base)
	if err != nil || pinnedErr != nil || currentID.ID != item.ID || !os.SameFile(target, pinned) {
		return fmt.Errorf("回收前文件树目标已经变化: %s", filepath.Join(s.parent, name))
	}
	return parent.Remove(base)
}

// index 职责：按原生相对路径组织证据；使用：完整及部分对账；边界：调用方先完成结构校验。
func index(entries []Entry) map[string]Entry {
	byPath := make(map[string]Entry, len(entries))
	for _, entry := range entries {
		byPath[entry.Relative] = entry
	}
	return byPath
}

// compare 职责：验证现状是原树或未变化的子集；使用：Verify 和 RemoveVerified；边界：任何外来对象均阻止后续操作。
func compare(root string, actual, expected []Entry, partial bool) error {
	if !Valid(expected) || (!partial && len(actual) != len(expected)) {
		return fmt.Errorf("文件树证据与当前对象不一致: %s", root)
	}
	byPath := index(expected)
	for _, entry := range actual {
		if original, ok := byPath[entry.Relative]; !ok || original != entry {
			return fmt.Errorf("文件树中有变化或未登记的对象: %s", filepath.Join(root, entry.Relative))
		}
	}
	return nil
}

// pathKey 职责：按运行平台比较本机路径；使用：规范锚点和防重复校验；边界：Windows 忽略大小写，其它平台保留大小写。
func pathKey(path string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}
