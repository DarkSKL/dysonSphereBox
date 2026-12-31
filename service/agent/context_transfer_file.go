package agent

// 文件职责：原生对话框选择的本地文件。边界：逐级拒绝符号链接和非普通文件，禁止继续解析正文中的地址。

import (
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"DysonSphereBox/agent/store"
)

const transferLimit = 256 << 10

// transferFile 绑定已选择的文件和父目录身份；之后只用本地基名和受限根重新打开。
type transferFile struct {
	path             string
	parent, original os.FileInfo
	digest           [sha256.Size]byte
	text             string
}

// directory 职责：只允许本机绝对路径和普通文件名。逐级下探，拒绝重解析、设备名与备用流。
func (f *transferFile) directory() (*os.Root, error) {
	path := f.path
	volume := filepath.VolumeName(path)
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.HasPrefix(volume, `\\`) ||
		len(volume) > 2 || strings.Contains(path[len(volume):], ":") || !strings.EqualFold(filepath.Ext(path), ".md") {
		return nil, store.Invalid
	}
	dir := filepath.Dir(path)
	if !filepath.IsLocal(filepath.Base(path)) {
		return nil, store.Invalid
	}
	root, err := os.OpenRoot(volume + string(filepath.Separator))
	if err != nil {
		return nil, err
	}
	relative := strings.TrimPrefix(dir[len(volume):], string(filepath.Separator))
	if relative != "" {
		for _, name := range strings.Split(relative, string(filepath.Separator)) {
			info, e := root.Lstat(name)
			if e != nil || !info.IsDir() || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
				root.Close()
				return nil, store.Invalid
			}
			child, e := root.OpenRoot(name)
			root.Close()
			if e != nil {
				return nil, e
			}
			root = child
		}
	}
	info, err := root.Stat(".")
	if err != nil || f.parent != nil && !os.SameFile(f.parent, info) {
		root.Close()
		return nil, store.Conflict
	}
	f.parent = info
	return root, nil
}

// read 职责：检查真实文件身份和字节，不相信扩展名或初次 Stat。确认期间仅复查，永不替换已预览文本。
func (f *transferFile) read() error {
	root, err := f.directory()
	if err != nil {
		return err
	}
	defer root.Close()
	name := filepath.Base(f.path)
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > transferLimit {
		return store.Invalid
	}
	file, err := root.Open(name)
	if err != nil {
		return err
	}
	defer file.Close()
	actual, err := file.Stat()
	if err != nil || !os.SameFile(info, actual) || !actual.Mode().IsRegular() {
		return store.Conflict
	}
	data, err := io.ReadAll(io.LimitReader(file, transferLimit+1))
	if err != nil || len(data) > transferLimit || len(data) == 0 || !utf8.Valid(data) {
		return store.Invalid
	}
	digest := sha256.Sum256(data)
	if f.original != nil {
		if !os.SameFile(f.original, actual) || f.digest != digest {
			return store.Conflict
		}
		return nil
	}
	text := strings.TrimPrefix(string(data), "\ufeff")
	for _, r := range text {
		if unicode.IsControl(r) && r != '\t' && r != '\n' && r != '\r' || unicode.Is(unicode.Cf, r) {
			return store.Invalid
		}
	}
	if strings.TrimSpace(text) == "" {
		return store.Invalid
	}
	f.original, f.digest, f.text = actual, digest, text
	return nil
}

// create 职责：原子排他创建，失败清除本次未完成的文件。已有同名、链接或变更的目录均拒绝。
func (f *transferFile) create(text string, confirm bool) error {
	root, err := f.directory()
	if err != nil {
		return err
	}
	defer root.Close()
	name := filepath.Base(f.path)
	if _, err = root.Lstat(name); !os.IsNotExist(err) {
		return store.Conflict
	}
	if !confirm {
		return nil
	}
	out, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return store.Unavailable
	}
	info, err := out.Stat()
	if err == nil {
		_, err = out.WriteString(text)
	}
	if err == nil {
		err = out.Sync()
	}
	closeErr := out.Close()
	if err != nil || closeErr != nil {
		if now, e := root.Lstat(name); e == nil && info != nil && os.SameFile(info, now) {
			_ = root.Remove(name)
		}
		return store.Unavailable
	}
	return nil
}
