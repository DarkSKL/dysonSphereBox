package media

// 文件职责：校验用户选中的图片和视频，将实际字节按内容编号保存。使用：导入暂存与编辑器素材选择。边界：不接受远程 URL、目录穿越或文件系统链接。

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	_ "golang.org/x/image/webp"
)

// 素材限额。职责：限制本机磁盘消耗；使用：复制时按实际字节计数；边界：不拆分超限文件。
const (
	// FileLimit 职责：限定单个原文件；使用：选择和拷贝；边界：512 MiB。
	FileLimit int64 = 512 << 20
	// TotalLimit 职责：限制一次主题导入；使用：所有引用共用；边界：1 GiB。
	TotalLimit int64 = 1 << 30
)

// assetName 职责：限定内部文件名；使用：资产读取和清理；边界：用户源文件名不受此限制。
var assetName = regexp.MustCompile(`^[a-f0-9]{64}\.(jpg|png|gif|webp|mp4)$`)

// IsInternal 职责：判断内容编号是否合法；使用：预览与读取；边界：仅允许一层文件名。
func IsInternal(ref string) bool {
	return strings.HasPrefix(ref, "assets/") && assetName.MatchString(strings.TrimPrefix(ref, "assets/"))
}

// Directory 职责：按后端已校验的账号定位便携库；使用：主题服务传入数据库所在目录；边界：不能使用文件声明的目录。
func Directory(base, owner string) string { return filepath.Join(base, "appData", "themes", owner) }

// RemoveCopy 职责：删除一份不再被引用的受管副本；使用：库层核实归属与引用后；边界：拒绝普通文件以外的对象和映射到外部的目录。
func RemoveCopy(dir, ref string) error {
	if !IsInternal(ref) {
		return errors.New("非托管素材不能清理")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	info, err := root.Lstat("assets")
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("素材目录异常")
	}
	info, err = root.Lstat(ref)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("异常素材已保留")
	}
	return root.Remove(ref)
}

// OpenLocal 职责：在指定根目录内读取普通文件；使用：配置引用、受管副本；边界：拒绝中间链接及非常规文件。
func OpenLocal(dir, ref string) (*os.File, error) {
	if !filepath.IsLocal(filepath.FromSlash(ref)) || path.Clean(ref) != ref || strings.ContainsAny(ref, "\\:") {
		return nil, errors.New("主题素材路径越界")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	current := ""
	for _, part := range strings.Split(ref, "/") {
		current = filepath.Join(current, part)
		st, e := root.Lstat(current)
		if e != nil {
			return nil, e
		}
		if st.Mode()&os.ModeSymlink != 0 || (!st.IsDir() && !st.Mode().IsRegular()) {
			return nil, errors.New("主题素材不能引用链接或特殊文件")
		}
	}
	f, err := root.Open(filepath.FromSlash(ref))
	if err != nil {
		return nil, err
	}
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() {
		f.Close()
		return nil, errors.New("主题素材需要普通文件")
	}
	return f, nil
}

// Types 职责：将受控后缀映射到媒体类型；使用：校验、预览和响应；边界：无脚本、SVG 或 HTML。
var Types = map[string]string{".jpg": "image/jpeg", ".png": "image/png", ".webp": "image/webp", ".gif": "image/gif", ".mp4": "video/mp4"}

// checkType 职责：核对扩展名、内容头及尺寸；使用：素材落盘之前；边界：视频最终解码由 WebView2 判断。
func checkType(f *os.File) (string, error) {
	ext := strings.ToLower(filepath.Ext(f.Name()))
	if ext == ".jpeg" {
		ext = ".jpg"
	}
	buf := make([]byte, 512)
	n, err := f.ReadAt(buf, 0)
	if err != nil && err != io.EOF {
		return "", err
	}
	if n < 12 || Types[ext] == "" || http.DetectContentType(buf[:n]) != Types[ext] {
		return "", errors.New("素材格式或内容不符，请使用 JPG、PNG、WebP、GIF 或 MP4 文件")
	}
	if ext != ".mp4" {
		cfg, _, e := image.DecodeConfig(io.NewSectionReader(f, 0, 8<<20))
		if e != nil || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > 100_000_000 {
			return "", errors.New("无法解析图片，或尺寸超过一亿像素")
		}
	}
	return ext, nil
}

// Copy 职责：将已打开的本地素材复制到账号或预览目录；使用：从普通文件起点复制；边界：只产生内容编号，不覆盖其他内容。
// 逻辑流：1. 检查媒体 => 2. 限流写临时副本 => 3. 同目录改名 => 4. 返回内部相对路径。
func Copy(dir string, source *os.File, remaining int64) (string, int64, error) {
	limit := min(FileLimit, remaining)
	info, err := source.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > limit {
		return "", 0, errors.New("素材为空、单文件超过 512 MiB 或本套素材超过 1 GiB")
	}
	ext, err := checkType(source)
	if err != nil {
		return "", 0, err
	}
	if err = os.MkdirAll(filepath.Join(dir, "assets"), 0700); err != nil {
		return "", 0, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", 0, err
	}
	defer root.Close()
	if st, e := root.Lstat("assets"); e != nil || !st.IsDir() {
		return "", 0, errors.New("素材目录不可用")
	}
	temp := path.Join("assets", ".part-"+RandomID())
	out, err := root.OpenFile(temp, os.O_WRONLY|os.O_EXCL|os.O_CREATE, 0600)
	if err != nil {
		return "", 0, err
	}
	defer root.Remove(temp)
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, hash), io.NewSectionReader(source, 0, limit+1))
	if err == nil {
		err = out.Sync()
	}
	closeErr := out.Close()
	if err != nil {
		return "", 0, err
	}
	if closeErr != nil {
		return "", 0, closeErr
	}
	if n != info.Size() || n > limit {
		return "", 0, errors.New("读取素材时文件发生了变化，请重试")
	}
	ref := fmt.Sprintf("assets/%x%s", hash.Sum(nil), ext)
	if err = install(root, temp, ref, n); err != nil {
		return "", 0, err
	}
	return ref, n, nil
}

// install 职责：同卷安装完整素材；使用：预览和正式副本；边界：同名但不匹配的目标拒绝覆盖。
func install(root *os.Root, from, to string, n int64) error {
	if st, err := root.Lstat(to); err == nil {
		if st.Mode().IsRegular() && st.Size() == n {
			// 相同名称与长度不能证明内容仍完整。只在复用已有副本时重读，拒绝覆盖损坏的文件。
			file, err := root.Open(to)
			if err != nil {
				return err
			}
			defer file.Close()
			hash := sha256.New()
			size, err := io.Copy(hash, io.LimitReader(file, n+1))
			if err == nil && size == n && path.Base(to) == fmt.Sprintf("%x%s", hash.Sum(nil), path.Ext(to)) {
				return nil
			}
		}
		return errors.New("素材库中已有损坏的同名文件，请修复后重试")
	} else if !os.IsNotExist(err) {
		return err
	}
	return root.Rename(from, to)
}
