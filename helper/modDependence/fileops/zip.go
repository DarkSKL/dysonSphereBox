package fileops

// 文件职责：提供 zip 缓存校验与单条目安全解压能力。
// 使用：BepInEx 和 Mod 安装器在复用下载缓存、遍历 zip 包并写入目标目录时调用。
// 边界：不负责打开完整安装流程、不发送进度事件、不校验包内容是否符合业务安装规范。

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"DysonSphereBox/helper/modDependence/packagecheck"
)

const (
	// MaxZipEntries 职责：限制单个 ZIP 中央目录条目数量；使用：所有通用 ZIP 解压入口预检；边界：目录条目也计入上限。
	MaxZipEntries = 10000
	// MaxZipFileBytes 职责：限制单个 ZIP 文件条目的解压字节数；使用：逐文件解压预算；边界：只限制解压后大小。
	MaxZipFileBytes int64 = 512 << 20
	// MaxZipTotalBytes 职责：限制单个 ZIP 的累计解压字节数；使用：逐包解压预算；边界：不限制 ZIP 压缩包本身的磁盘大小。
	MaxZipTotalBytes int64 = 2 << 30
)

// zipExtractionBudget 记录一次 ZIP 解压已写出的字节数。
// 职责：把单文件和单包累计预算传递给每个条目写入。
// 使用：ExtractZipArchiveWithContext 的内部循环。
// 边界：只在单次解压调用内使用，不跨 ZIP 包共享。
type zipExtractionBudget struct {
	total int64
}

// IsValidZipFile 判断路径是否指向可打开的 zip 文件。
// 职责：快速验证本地文件是否具备基本 zip 结构。
// 使用：下载安装缓存复用前调用，避免使用损坏的 partial 或旧缓存文件。
// 边界：只验证 zip 结构可打开，不校验包内容是否符合 BepInEx 或 Mod 安装规范。
func IsValidZipFile(path string) bool {
	reader, err := zip.OpenReader(path)
	if err != nil {
		return false
	}
	defer reader.Close()

	return true
}

// ExtractZipFile 将单个 zip 条目安全解压到目标目录。
// 职责：把单个 zip 条目写入目标目录并防止路径穿越。
// 使用：BepInEx 和 Mod 安装器遍历 zip 包时逐条调用，统一处理路径穿越与目录项创建。
// 边界：只处理单个条目，不负责打开或关闭 zip 读取器，也不发送进度事件。
// 逻辑流：1. 归一化条目名 => 2. 拼接并校验目标路径 => 3. 目录项创建目录 => 4. 文件项复制字节到目标文件。
func ExtractZipFile(file *zip.File, destinationDir string) error {
	return ExtractZipFileWithContext(context.Background(), file, destinationDir)
}

// ExtractZipFileWithContext 解压单条目并响应取消。
// 职责：中止大文件的解压写入；使用：前置框架可取消解压；边界：沿用路径穿越检查，半写入文件留在缓存目录。
func ExtractZipFileWithContext(ctx context.Context, file *zip.File, destinationDir string) error {
	return extractZipFileWithBudget(ctx, file, destinationDir, &zipExtractionBudget{})
}

// ExtractZipArchiveWithContext 安全解压完整 ZIP 并响应取消。
// 职责：统一执行条目数量、单文件大小、累计大小、路径边界和符号链接检查。
// 使用：模组、BepInEx 和环境 Mod 导入在整包写入时调用，可选回调用于进度通知。
// 边界：按原始条目计预算，重复异内容在写入前中止；不套用普通模组的框架或上传限制。
// 逻辑流：校验整包预算 => 预检同名并去重 => 按唯一条目报告进度与执行解压。
func ExtractZipArchiveWithContext(ctx context.Context, zipPath string, destinationDir string, onEntry func(index int, total int) error) error {
	reader, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer reader.Close()
	if err := ValidateZipEntries(reader.File); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ErrInstallCancelled
	}
	entries, err := packagecheck.UniqueZipEntries(reader.File)
	if err != nil {
		return err
	}
	budget := &zipExtractionBudget{}
	for index, file := range entries {
		if ctx.Err() != nil {
			return ErrInstallCancelled
		}
		if onEntry != nil {
			if err := onEntry(index, len(entries)); err != nil {
				return err
			}
		}
		if err := extractZipFileWithBudget(ctx, file, destinationDir, budget); err != nil {
			return err
		}
	}
	return nil
}

// ValidateZipEntries 预检 ZIP 中央目录的条目和声明大小。
// 职责：在创建文件前拒绝明显超限、加密或符号链接包，减少恶意包造成的写盘影响。
// 使用：完整 ZIP 解压入口打开中央目录后调用。
// 边界：中央目录声明不可信，实际读取仍由写入预算再次限制。
func ValidateZipEntries(files []*zip.File) error {
	if len(files) > MaxZipEntries {
		return fmt.Errorf("ZIP 条目数量超过上限 %d", MaxZipEntries)
	}
	var total int64
	for _, file := range files {
		if file.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("ZIP 条目包含符号链接: %s", file.Name)
		}
		if file.Flags&1 != 0 {
			return fmt.Errorf("ZIP 包含加密条目，无法安全解压: %s", file.Name)
		}
		if file.UncompressedSize64 > uint64(MaxZipFileBytes) {
			return fmt.Errorf("ZIP 单文件解压大小超过上限 512 MiB: %s", file.Name)
		}
		declared := int64(file.UncompressedSize64)
		if declared > MaxZipTotalBytes-total {
			return fmt.Errorf("ZIP 累计解压大小超过上限 2 GiB")
		}
		total += declared
	}
	return nil
}

// extractZipFileWithBudget 写出一个带单文件和累计预算的 ZIP 条目。
// 职责：在规范路径内安全创建目录并限制实际读取字节数。
// 使用：ExtractZipFileWithContext 和完整 ZIP 解压循环调用。
// 边界：目标目录链含符号链接、条目为符号链接或实际输出超限时拒绝写入。
func extractZipFileWithBudget(ctx context.Context, file *zip.File, destinationDir string, budget *zipExtractionBudget) error {
	if ctx.Err() != nil {
		return ErrInstallCancelled
	}
	if file == nil {
		return fmt.Errorf("ZIP 条目为空")
	}
	if file.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("ZIP 条目包含符号链接: %s", file.Name)
	}
	entryName := NormalizeZipEntryName(file.Name)
	if entryName == "" {
		return nil
	}
	targetPath := filepath.Join(destinationDir, filepath.FromSlash(strings.TrimSuffix(entryName, "/")))
	if !IsSubPath(destinationDir, targetPath) {
		return fmt.Errorf("ZIP 条目路径越界: %s", file.Name)
	}

	if IsZipDirectoryEntry(file, entryName) {
		if err := RemoveBlockingFile(targetPath); err != nil {
			return err
		}
		return EnsureSafeDirectory(destinationDir, targetPath)
	}

	if err := EnsureSafeDirectory(destinationDir, filepath.Dir(targetPath)); err != nil {
		return err
	}
	if info, err := os.Lstat(targetPath); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("ZIP 目标文件不能是符号链接: %s", targetPath)
	} else if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("检查 ZIP 目标文件失败: %w", err)
	}

	source, err := file.Open()
	if err != nil {
		return err
	}
	defer source.Close()

	target, err := os.OpenFile(targetPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, file.Mode())
	if err != nil {
		return err
	}
	defer target.Close()

	reader := &zipBudgetReader{
		reader:      newContextReader(ctx, source),
		budget:      budget,
		fileWritten: 0,
	}
	_, err = io.Copy(target, reader)
	if err != nil {
		return err
	}
	return nil
}

// zipBudgetReader 统计实际读取字节并在达到任一上限前停止。
// 职责：防止中央目录声明偏小或高压缩比数据绕过预检继续写盘。
// 使用：extractZipFileWithBudget 包装 ZIP 条目读取器。
// 边界：读取器返回上限错误后，调用方应终止当前 ZIP 解压。
type zipBudgetReader struct {
	reader      io.Reader
	budget      *zipExtractionBudget
	fileWritten int64
}

// Read 按剩余预算读取 ZIP 内容。
// 职责：限制单文件和单包实际输出字节数。
// 使用：io.Copy 从条目读取时调用。
// 边界：超限时不再向调用方交付额外字节。
func (reader *zipBudgetReader) Read(p []byte) (int, error) {
	if reader.fileWritten >= MaxZipFileBytes {
		return 0, fmt.Errorf("ZIP 单文件解压大小超过上限 512 MiB")
	}
	if reader.budget.total >= MaxZipTotalBytes {
		return 0, fmt.Errorf("ZIP 累计解压大小超过上限 2 GiB")
	}
	remainingFile := MaxZipFileBytes - reader.fileWritten
	remainingTotal := MaxZipTotalBytes - reader.budget.total
	if int64(len(p)) > remainingFile {
		p = p[:remainingFile]
	}
	if int64(len(p)) > remainingTotal {
		p = p[:remainingTotal]
	}
	n, err := reader.reader.Read(p)
	reader.fileWritten += int64(n)
	reader.budget.total += int64(n)
	return n, err
}

// NormalizeZipEntryName 清洗 zip 条目名中的分隔符和绝对路径前缀。
// 职责：把 zip 条目名归一化为后续路径拼接可用的相对形式。
// 使用：ExtractZipFile 写入目标路径前调用，保证后续路径拼接使用相对条目。
// 边界：不解析 .. 片段，路径越界由 IsSubPath 在最终目标路径上判断。
func NormalizeZipEntryName(entryName string) string {
	entryName = strings.ReplaceAll(entryName, "\\", "/")
	entryName = strings.TrimLeft(entryName, "/")
	return entryName
}

// IsZipDirectoryEntry 判断 zip 条目是否表示目录。
// 职责：统一识别 zip 条目中的目录项表达。
// 使用：ExtractZipFile 区分目录创建和文件写入流程。
// 边界：兼容 FileInfo 与名称尾部斜杠两种目录表达，不校验目录内容。
func IsZipDirectoryEntry(file *zip.File, entryName string) bool {
	return file.FileInfo().IsDir() || strings.HasSuffix(entryName, "/")
}
