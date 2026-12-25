package packagecheck

// 文件职责：比对、校验和读取 ZIP 条目，并将预检条目写入私有工作目录。
// 使用：历史预览、资源导入、框架与模组准备按各自路径规则调用。
// 边界：整包预算由调用方预检，本包不判断框架布局或游戏安装归属。

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"hash/crc32"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// MaxArchiveBytes 职责：限制 ZIP 归档本身的大小。使用：下载和缓存快照。边界：解压后的单条目和整包预算独立检查。
const MaxArchiveBytes int64 = 512 << 20

// MaxModManifestBytes 职责：统一模组清单的读取上限。使用：上传预览、目录扫描和 Thunderstore 准备。边界：按原始字节数计算，包含 UTF-8 BOM。
const MaxModManifestBytes = 256 << 10

// UniqueZipEntries 职责：按便携规则预检 ZIP。使用：现有预览与导入。边界：调用方先校验整包预算。
func UniqueZipEntries(files []*zip.File) ([]*zip.File, error) {
	return UniquePortableZipEntries(context.Background(), files)
}

// UniquePortableZipEntries 职责：预检可移植的 ZIP 条目，并合并同内容重复项。使用：框架和模组准备阶段。边界：调用方先校验整包预算，读取重复项可取消。
func UniquePortableZipEntries(ctx context.Context, files []*zip.File) ([]*zip.File, error) {
	return UniquePortableZipEntriesWithDigest(ctx, files, func(entry *zip.File) (string, error) { return zipDigest(ctx, entry) })
}

// UniquePortableZipEntriesWithDigest 职责：以调用者提供的正文摘要预检 ZIP。使用：预览在原始路径与布局落点去重间复用已校验摘要。边界：摘要函数须读取并校验完整正文。
func UniquePortableZipEntriesWithDigest(ctx context.Context, files []*zip.File, digestEntry func(*zip.File) (string, error)) ([]*zip.File, error) {
	entries := make([]*zip.File, 0, len(files))
	seen := make(Targets)
	for _, entry := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name, err := portableZipName(entry)
		if err != nil {
			return nil, err
		}
		if name == "" {
			continue
		}
		var digest func() (string, error)
		if !IsZipDirectory(entry) {
			digest = func() (string, error) { return digestEntry(entry) }
		}
		keep, err := seen.Add(name, entry.Name, digest)
		if err != nil {
			return nil, err
		}
		if keep {
			entries = append(entries, entry)
		}
	}
	return entries, ctx.Err()
}

// IsZipDirectory 职责：识别 ZIP 中的目录条目。使用：预检、解压和框架布局校验。边界：兼容正反斜杠结尾和目录模式位。
func IsZipDirectory(entry *zip.File) bool {
	return entry.FileInfo().IsDir() || strings.HasSuffix(entry.Name, "/") || strings.HasSuffix(entry.Name, "\\")
}

// 职责：提取经过可移植性校验的条目路径。使用：框架和模组的预检与写入。边界：仅空的 ./ 目录可跳过，不接受绝对路径、特殊文件或目录正文。
func portableZipName(entry *zip.File) (string, error) {
	name := strings.ReplaceAll(entry.Name, "\\", "/")
	if strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("ZIP 包含绝对路径：%q", entry.Name)
	}
	if !entry.Mode().IsRegular() && entry.Mode().Type() != os.ModeDir {
		return "", fmt.Errorf("ZIP 包含特殊文件：%q", name)
	}
	if IsZipDirectory(entry) {
		if entry.UncompressedSize64 != 0 {
			return "", fmt.Errorf("ZIP 目录条目含文件内容：%q", name)
		}
		if name == "./" {
			return "", nil
		}
	}
	name = strings.TrimSuffix(strings.TrimPrefix(name, "./"), "/")
	return name, CheckRelativePath(name)
}

// ZipDigest 职责：流式计算条目摘要。使用：历史预览和布局冲突检查。边界：调用者先校验条目预算，不信任 CRC 作为同内容证据。
func ZipDigest(entry *zip.File) (string, error) {
	return zipDigest(context.Background(), entry)
}

// 职责：计算可取消的条目摘要。使用：重复条目和历史布局入口共用。边界：同时检查条目的长度和 ZIP CRC。
func zipDigest(ctx context.Context, entry *zip.File) (string, error) {
	hash := sha256.New()
	if err := CopyZipEntry(ctx, entry, hash); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// CopyZipEntry 职责：流式读取条目并校验其声明大小及 CRC。使用：摘要、归档校验和私有目录写入。边界：调用方先校验整包预算，返回标准上下文错误。
func CopyZipEntry(ctx context.Context, entry *zip.File, out io.Writer) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if entry.UncompressedSize64 >= math.MaxInt64 {
		return fmt.Errorf("ZIP 条目解压大小无效")
	}
	stream, err := entry.Open()
	if err != nil {
		return err
	}
	defer stream.Close()
	var zeroCRC hash.Hash32
	if entry.CRC32 == 0 {
		// 标准库对部分声明为零的 CRC 会跳过比较。对长度合法的正文也要核对零是否真实。
		zeroCRC = crc32.NewIEEE()
		out = io.MultiWriter(out, zeroCRC)
	}
	size := int64(entry.UncompressedSize64)
	n, err := io.Copy(out, io.LimitReader(zipEntryReader{ctx, stream}, size+1))
	if err != nil {
		return err
	}
	if n != size {
		return fmt.Errorf("ZIP 条目解压大小不符")
	}
	if zeroCRC != nil && zeroCRC.Sum32() != 0 {
		return zip.ErrChecksum
	}
	return nil
}

// zipEntryReader 职责：在每次读取前检查取消。使用：复制 ZIP 条目。边界：底层读取错误原样返回。
type zipEntryReader struct {
	ctx context.Context
	in  io.Reader
}

// Read 职责：取消后停止读取 ZIP 条目。使用：io.Copy 的分块复制。边界：不关闭由调用方管理的流。
func (r zipEntryReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.in.Read(p)
}

// ExtractZipFile 职责：将预检条目写入调用者持有的私有根。使用：框架和模组整包解压。
// 边界：拒绝链接目录和覆盖现有文件，保留写入及关闭错误，半成品由工作目录所有者清理。
func ExtractZipFile(ctx context.Context, entry *zip.File, root *os.Root) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	name, err := portableZipName(entry)
	if err != nil || name == "" {
		return err
	}
	directory := IsZipDirectory(entry)
	dir := path.Dir(name)
	if directory {
		dir = name
	}
	if dir != "." {
		parent := ""
		for part := range strings.SplitSeq(dir, "/") {
			parent = filepath.Join(parent, part)
			err := root.Mkdir(parent, 0o755)
			if err == nil {
				continue
			}
			if !os.IsExist(err) {
				return err
			}
			info, err := root.Lstat(parent)
			if err != nil {
				return err
			}
			if info.Mode().Type() != os.ModeDir {
				return fmt.Errorf("ZIP 目标目录链包含链接或非目录：%q", parent)
			}
		}
	}
	if directory {
		return nil
	}
	// 私有副本保留执行位，并允许创建者清理源中标记为只读的文件。
	out, err := root.OpenFile(filepath.FromSlash(name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, entry.Mode().Perm()|0o600)
	if err != nil {
		return err
	}
	readErr := CopyZipEntry(ctx, entry, out)
	return errors.Join(readErr, out.Close())
}
