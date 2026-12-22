package environment

// 文件职责：提供环境管理文件镜像同步、校验和安全删除能力。
// 使用：环境管理服务在首次纳管、启用、禁用 Mod/蓝图时调用这些低层文件操作。
// 边界：只处理文件系统细节，不访问数据库、不决定业务状态、不记录系统日志。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/utils"
)

// SyncedFilePlan 描述一次镜像复制完成后的文件证据。
// 职责：保存源路径、目标路径、相对路径、hash 和文件大小。
// 使用：服务层把该结构转换为 EnvSyncedFile 持久化。
// 边界：该结构不包含资源 ID；归属关系由服务层补充。
type SyncedFilePlan struct {
	// SourcePath 职责：保存客户端镜像源文件路径；使用：同步记录和诊断；边界：不用于删除目标文件。
	SourcePath string
	// TargetPath 职责：保存写入游戏目录的目标路径；使用：同步记录和禁用前复核；边界：服务层必须保证位于允许根目录。
	TargetPath string
	// RelativePath 职责：保存相对同步根的路径；使用：展示和重新定位；边界：必须来自 filepath.Rel。
	RelativePath string
	// SHA256 职责：保存写入后目标文件 hash；使用：禁用前确认未被外部修改；边界：为空不能视为匹配。
	SHA256 string
	// FileSize 职责：保存写入后目标文件大小；使用：展示和诊断；边界：不替代 hash。
	FileSize int64
}

// ImportedFilePlan 描述导入到客户端资源库或存档目录后的文件证据。
// 职责：保存导入源文件、目标文件、相对路径和文件指纹。
// 使用：服务层导入蓝图、导入存档和导出存档后刷新列表或记录操作时读取。
// 边界：不包含资源 ID 或用户选择，冲突处理由服务层决定。
type ImportedFilePlan struct {
	// SourcePath 职责：保存导入来源文件路径；使用：诊断导入来源；边界：不用于后续删除。
	SourcePath string
	// TargetPath 职责：保存导入目标文件路径；使用：刷新扫描和诊断；边界：调用方必须保证位于允许根目录。
	TargetPath string
	// RelativePath 职责：保存相对目标根的路径；使用：列表刷新和同步证据；边界：单文件导入时通常为文件名。
	RelativePath string
	// SHA256 职责：保存导入完成后目标文件 hash；使用：校验与诊断；边界：不替代业务状态。
	SHA256 string
	// FileSize 职责：保存导入完成后的文件大小；使用：前端提示和诊断；边界：不替代 hash。
	FileSize int64
	// Created 职责：标明该文件由本批新建；使用：区分复用与新建；边界：不能据此接管已有文件。
	Created bool
}

// SyncEvidence 职责：将本次复制证据按完整相对路径转换为同步记录；使用：蓝图启用和明确纳管。
// 边界：不决定已有文件能否接管，调用方必须先核对归属。
func (plan ImportedFilePlan) SyncEvidence(relativePath string) SyncedFilePlan {
	return SyncedFilePlan{
		SourcePath:   plan.SourcePath,
		TargetPath:   plan.TargetPath,
		RelativePath: filepath.ToSlash(filepath.Clean(relativePath)),
		SHA256:       plan.SHA256,
		FileSize:     plan.FileSize,
	}
}

// ExtractZipToDirectorySafely 将 zip 文件安全解压到目标目录。
// 职责：逐条清洗 zip 条目并防止路径穿越，供导入流程先落入临时目录。
// 使用：ImportMod 和市场 PrepareImport 处理已选定的 zip 包时调用。
// 边界：只负责解压字节，不判断包内内容是否是有效 Mod。
// 逻辑流：1. 按字面路径核对来源和解压目录 => 2. 交由受限解压器写入临时区。
func ExtractZipToDirectorySafely(zipPath string, destinationDir string) error {
	zipPath = cleanResourcePath(zipPath)
	destinationDir = cleanResourcePath(destinationDir)
	if !utils.FileExists(zipPath) {
		return fmt.Errorf("zip 文件不存在: %s", zipPath)
	}
	if destinationDir == "" {
		return fmt.Errorf("解压目标目录为空")
	}
	if err := fileops.ExtractZipArchiveWithContext(context.Background(), zipPath, destinationDir, nil); err != nil {
		return fmt.Errorf("解压 zip 文件失败: %w", err)
	}
	return nil
}

// CopyDirectoryMirrorSafely 职责：按完整目录复制并返回最终文件证据。
// 使用：单目录镜像；边界：仅允许新增或复用完全相同的目录，不能向旧目录补写部分文件。
func CopyDirectoryMirrorSafely(sourceRoot string, targetRoot string) ([]SyncedFilePlan, error) {
	targetRoot = cleanResourcePath(targetRoot)
	if targetRoot == "" {
		return nil, fmt.Errorf("目标目录为空")
	}
	plans, _, err := CopyDirectoryAsNameSafely(sourceRoot, filepath.Dir(targetRoot), filepath.Base(targetRoot))
	return plans, err
}

// CopyDirectoryIntoRootSafely 职责：保持源目录基名入库；使用：单包目录导入；边界：不改名、不合并、不解压。
func CopyDirectoryIntoRootSafely(sourceDir string, targetRoot string) ([]SyncedFilePlan, string, error) {
	return CopyDirectoryAsNameSafely(sourceDir, targetRoot, filepath.Base(sourceDir))
}

// CopyDirectoryAsNameSafely 职责：按选定名称导入单包，复用批处理的完整比对和暂存。
// 使用：调用方已准备好来源与名称；边界：只接受单段目录名，冲突时保留旧目录原状。
func CopyDirectoryAsNameSafely(sourceDir string, targetRoot string, targetName string) ([]SyncedFilePlan, string, error) {
	targetRoot = cleanResourcePath(targetRoot)
	sources := []ModImportSource{{Directory: cleanResourcePath(sourceDir), Name: targetName}}
	var files []SyncedFilePlan
	err := ImportModDirectories(sources, targetRoot, targetRoot, func(imported []ImportedModDirectory) error {
		files = imported[0].Files
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return files, filepath.Join(targetRoot, targetName), nil
}

// CopySingleFileSafely 将单个文件复制到目标路径。
// 职责：为蓝图单文件同步提供和目录镜像一致的冲突检测与原子写入。
// 使用：EnableBlueprint 和首次同步蓝图纳管时调用。
// 边界：不会覆盖不同 hash 的未知目标文件；目标目录由函数自动创建。
func CopySingleFileSafely(sourcePath string, targetPath string, relativePath string) (SyncedFilePlan, error) {
	sourcePath = cleanResourcePath(sourcePath)
	targetPath = cleanResourcePath(targetPath)
	if !utils.FileExists(sourcePath) {
		return SyncedFilePlan{}, fmt.Errorf("源文件不存在: %s", sourcePath)
	}
	if strings.TrimSpace(relativePath) == "" {
		relativePath = filepath.Base(targetPath)
	}
	return CopyFileSafely(sourcePath, targetPath, relativePath)
}

// OverwriteSingleFileWithEvidence 职责：按明确授权替换单个普通文件并返回证据。
// 使用：冲突修复、生成蓝图保存；边界：校验临时文件后同卷替换，不先删除旧文件，不接管链接。
func OverwriteSingleFileWithEvidence(sourcePath, targetPath, relativePath string) (SyncedFilePlan, error) {
	return OverwriteFileWithCommit(sourcePath, targetPath, relativePath, nil)
}

// OverwriteFileWithCommit 职责：覆盖已确认的同名文件，登记失败时按原始内容恢复。
// 使用：生成器明确确认覆盖后传入同步记录回调；边界：回调只提交数据库事务，文件被外部改动时保留现场和原文件备份。
// 逻辑流：检查普通文件 => 暂存和校验 => 必要时备份旧内容 => 同卷替换 => 登记失败时核对本次文件身份后恢复。
func OverwriteFileWithCommit(sourcePath, targetPath, relativePath string, finalize func(SyncedFilePlan) error) (SyncedFilePlan, error) {
	sourcePath = cleanResourcePath(sourcePath)
	targetPath = cleanResourcePath(targetPath)
	if info, err := os.Lstat(sourcePath); err != nil || !info.Mode().IsRegular() {
		return SyncedFilePlan{}, fmt.Errorf("源文件不存在或不是普通文件: %s", sourcePath)
	}
	if targetPath == "" {
		return SyncedFilePlan{}, fmt.Errorf("目标路径为空")
	}
	if strings.TrimSpace(relativePath) == "" {
		relativePath = filepath.Base(targetPath)
	}
	hash, size, err := HashFile(sourcePath)
	if err != nil {
		return SyncedFilePlan{}, err
	}
	old, statErr := os.Lstat(targetPath)
	if statErr != nil && !os.IsNotExist(statErr) {
		return SyncedFilePlan{}, statErr
	}
	if statErr == nil && !old.Mode().IsRegular() {
		return SyncedFilePlan{}, fmt.Errorf("目标不是普通文件: %s", targetPath)
	}
	file := resourceBatchFile{plan: ImportedFilePlan{
		SourcePath: sourcePath, TargetPath: targetPath, SHA256: hash, FileSize: size, Created: true,
	}}
	defer file.cleanup()
	if err := file.prepare(); err != nil {
		return SyncedFilePlan{}, err
	}
	plan := file.plan.SyncEvidence(relativePath)
	var backup string
	if statErr == nil && finalize != nil {
		// 备份使用独立名称；恢复受阻时不能被常规临时文件清理误删。
		snapshot, err := os.CreateTemp(filepath.Dir(targetPath), ".dsbox-previous-*.bak")
		if err != nil {
			return SyncedFilePlan{}, err
		}
		backup = snapshot.Name()
		defer func() {
			if backup != "" {
				_ = os.Remove(backup)
			}
		}()
		if err := copyIntoTemporaryFile(targetPath, snapshot); err != nil {
			return SyncedFilePlan{}, err
		}
		previous, _, err := HashFile(backup)
		if err != nil {
			return SyncedFilePlan{}, err
		}
		current, _, err := HashFile(targetPath)
		if err != nil || current != previous {
			return SyncedFilePlan{}, fmt.Errorf("覆盖前目标内容已变化，请重新确认: %s", targetPath)
		}
	}
	if statErr == nil {
		current, err := os.Lstat(targetPath)
		if err != nil || !current.Mode().IsRegular() || !os.SameFile(old, current) {
			return SyncedFilePlan{}, fmt.Errorf("覆盖前目标已被替换: %s", targetPath)
		}
		if err := os.Rename(file.temp, targetPath); err != nil {
			return SyncedFilePlan{}, fmt.Errorf("提交覆盖文件失败: %w", err)
		}
	} else if err := fileops.PublishNew(file.temp, targetPath); err != nil {
		return SyncedFilePlan{}, fmt.Errorf("提交新文件失败: %w", err)
	}
	file.published = true
	if finalize != nil {
		if err := finalize(plan); err != nil {
			if backup == "" {
				return SyncedFilePlan{}, errors.Join(err, file.rollback())
			}
			if checkErr := file.checkPublished(targetPath); checkErr == nil {
				if restoreErr := os.Rename(backup, targetPath); restoreErr == nil {
					return SyncedFilePlan{}, err
				} else {
					err = errors.Join(err, restoreErr)
				}
			} else {
				err = errors.Join(err, checkErr)
			}
			retained := backup
			backup = ""
			return SyncedFilePlan{}, fmt.Errorf("无法自动恢复原文件，备份保留在 %s: %w", retained, err)
		}
	}
	return plan, nil
}

// ImportFilesIntoRootSafely 职责：预检并批量提交普通文件；使用：合集、蓝图导出等不需要提交回调的流程。
// 边界：不递归目录，同名同内容复用，失败不修改已有文件。
func ImportFilesIntoRootSafely(sourcePaths []string, targetRoot string) ([]ImportedFilePlan, error) {
	return ImportFilesIntoRootWithCommit(sourcePaths, targetRoot, nil)
}

// ImportFilesIntoRootWithCommit 职责：复用存档的预检、暂存和回滚流程，最后核对资源列表或登记证据。
// 使用：蓝图导入与明确纳管；边界：回调失败只撤销本次新增，返回的证据按实际目标去重。
func ImportFilesIntoRootWithCommit(sourcePaths []string, targetRoot string, finalize func([]ImportedFilePlan) error) ([]ImportedFilePlan, error) {
	return commitResourceBatch(sourcePaths, []string{cleanResourcePath(targetRoot)}, finalize)
}

// WriteTextFileIntoRootSafely 将文本内容写入目标根目录下的单个文件。
// 职责：为蓝图快速导入提供临时文件写入、冲突检测和校验能力。
// 使用：QuickImportBlueprint 调用，把蓝图编码保存为 .txt 文件。
// 边界：overwrite 为 false 时目标已存在且内容不同会返回冲突，为 true 时原子覆盖；调用方负责校验名称。
func WriteTextFileIntoRootSafely(targetRoot string, fileName string, content string, overwrite bool) (ImportedFilePlan, error) {
	targetRoot = cleanResourcePath(targetRoot)
	if targetRoot == "" {
		return ImportedFilePlan{}, fmt.Errorf("目标根目录为空")
	}
	if strings.TrimSpace(fileName) == "" || !filepath.IsLocal(fileName) || filepath.Base(fileName) != fileName || fileName == "." {
		return ImportedFilePlan{}, fmt.Errorf("目标文件名无效")
	}
	if err := fileops.EnsureSafeDirectory(targetRoot, targetRoot); err != nil {
		return ImportedFilePlan{}, fmt.Errorf("创建目标目录失败: %w", err)
	}
	tempDir, err := os.MkdirTemp(targetRoot, ".dsbox-write-*")
	if err != nil {
		return ImportedFilePlan{}, fmt.Errorf("创建临时目录失败: %w", err)
	}
	defer os.RemoveAll(tempDir)
	tempPath := filepath.Join(tempDir, fileName)
	if err := os.WriteFile(tempPath, []byte(content), 0644); err != nil {
		return ImportedFilePlan{}, fmt.Errorf("写入临时文件失败: %w", err)
	}
	targetPath := filepath.Join(targetRoot, fileName)
	if !fileops.IsSubPath(targetRoot, targetPath) {
		return ImportedFilePlan{}, fmt.Errorf("目标文件越界: %s", targetPath)
	}
	copyFile := CopySingleFileSafely
	if overwrite {
		copyFile = OverwriteSingleFileWithEvidence
	}
	syncedPlan, err := copyFile(tempPath, targetPath, fileName)
	if err != nil {
		return ImportedFilePlan{}, err
	}
	return ImportedFilePlan{
		SourcePath:   tempPath,
		TargetPath:   syncedPlan.TargetPath,
		RelativePath: syncedPlan.RelativePath,
		SHA256:       syncedPlan.SHA256,
		FileSize:     syncedPlan.FileSize,
	}, nil
}

// CopyFileSafely 职责：原子复制普通文件并返回写入证据；使用：单文件同步、临时 DLL 与跨卷快照复制。
// 边界：已有同内容文件只读复用，已有不同内容、目标链接和提交前被抢占均不覆盖。
func CopyFileSafely(sourcePath string, targetPath string, relativePath string) (SyncedFilePlan, error) {
	if info, err := os.Lstat(sourcePath); err != nil || !info.Mode().IsRegular() {
		return SyncedFilePlan{}, fmt.Errorf("源文件不存在或不是普通文件: %s", sourcePath)
	}
	if targetPath == "" {
		return SyncedFilePlan{}, fmt.Errorf("目标路径为空")
	}
	hash, size, err := HashFile(sourcePath)
	if err != nil {
		return SyncedFilePlan{}, err
	}
	file := resourceBatchFile{plan: ImportedFilePlan{
		SourcePath: sourcePath, TargetPath: targetPath, SHA256: hash, FileSize: size, Created: true,
	}}
	if info, err := os.Lstat(targetPath); err == nil {
		if !info.Mode().IsRegular() {
			return SyncedFilePlan{}, fmt.Errorf("目标不是普通文件: %s", targetPath)
		}
		targetHash, _, err := HashFile(targetPath)
		if err != nil {
			return SyncedFilePlan{}, err
		}
		if targetHash != hash {
			return SyncedFilePlan{}, fmt.Errorf("目标文件已存在且内容不同: %s", targetPath)
		}
		return file.plan.SyncEvidence(relativePath), nil
	} else if !os.IsNotExist(err) {
		return SyncedFilePlan{}, err
	}
	defer file.cleanup()
	if err := file.prepare(); err != nil {
		return SyncedFilePlan{}, err
	}
	if err := fileops.PublishNew(file.temp, targetPath); err != nil {
		return SyncedFilePlan{}, fmt.Errorf("提交目标文件失败: %w", err)
	}
	return file.plan.SyncEvidence(relativePath), nil
}

// HashFileWhenVisible 在文件系统短暂延迟后读取目标文件指纹。
// 职责：为 Documents、云同步目录或安全软件扫描导致的瞬时不可见提供轻量重试。
// 使用：蓝图迁移在确认旧游戏侧文件仍存在且未被修改时调用。
// 边界：只等待文件重新可见并计算 hash；持续不存在、目录路径或读取失败仍返回原始错误。
func HashFileWhenVisible(targetPath string) (string, int64, error) {
	const attempts = 5
	const delay = 120 * time.Millisecond
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		info, statErr := os.Stat(targetPath)
		if statErr == nil && !info.IsDir() {
			hash, size, hashErr := HashFile(targetPath)
			if hashErr == nil {
				return hash, size, nil
			}
			lastErr = hashErr
		} else if statErr != nil {
			lastErr = statErr
		} else {
			lastErr = fmt.Errorf("目标路径是目录: %s", targetPath)
		}
		if attempt < attempts-1 {
			time.Sleep(delay)
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("目标文件不可用: %s", targetPath)
	}
	return "", 0, lastErr
}

// RemoveFileIfHashMatches 按同步记录 hash 安全删除目标文件。
// 职责：只删除仍与记录 hash 一致的目标文件，避免误删用户手动修改文件。
// 使用：DisableMod 和 DisableBlueprint 删除已登记文件时调用。
// 边界：目标文件缺失视为已删除；hash 不一致返回错误并保留文件。
func RemoveFileIfHashMatches(targetPath string, expectedSHA256 string) error {
	if !utils.FileExists(targetPath) {
		return nil
	}
	if strings.TrimSpace(expectedSHA256) == "" {
		return fmt.Errorf("缺少同步 hash，拒绝删除: %s", targetPath)
	}
	currentSHA256, _, err := HashFile(targetPath)
	if err != nil {
		return err
	}
	if currentSHA256 != expectedSHA256 {
		return fmt.Errorf("目标文件已被修改，拒绝删除: %s", targetPath)
	}
	if err := os.Remove(targetPath); err != nil {
		return fmt.Errorf("删除目标文件失败: %w", err)
	}
	return nil
}

// MovePathWithinRootSafely 在同一根目录内移动文件或目录。
// 职责：校验源和目标都位于根目录内，并拒绝覆盖已存在目标。
// 使用：MoveBlueprintItem 调整客户端蓝图目录树时调用。
// 边界：只做本地资源库移动，不同步游戏侧已启用文件迁移。
func MovePathWithinRootSafely(root string, sourcePath string, targetPath string) error {
	root = utils.CleanPath(root)
	sourcePath = utils.CleanPath(sourcePath)
	targetPath = utils.CleanPath(targetPath)
	if root == "" || sourcePath == "" || targetPath == "" {
		return fmt.Errorf("移动路径不能为空")
	}
	if !fileops.IsSubPath(root, sourcePath) || !fileops.IsSubPath(root, targetPath) {
		return fmt.Errorf("移动路径越界")
	}
	if _, err := os.Stat(sourcePath); err != nil {
		return fmt.Errorf("源路径不可用: %w", err)
	}
	if pathExists(targetPath) {
		return fmt.Errorf("目标路径已存在: %s", targetPath)
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
		return fmt.Errorf("创建目标父目录失败: %w", err)
	}
	if err := os.Rename(sourcePath, targetPath); err != nil {
		return fmt.Errorf("移动路径失败: %w", err)
	}
	return nil
}

// RemovePathWithinRootSafely 删除根目录内的文件或目录。
// 职责：在确认路径位于根目录内后删除客户端资源库节点。
// 使用：DeleteMod 和 DeleteBlueprintItem 在已禁用后清理客户端镜像。
// 边界：按库源原名操作，不展开变量或删除根目录本身；路径不存在视为成功。
// 逻辑流：1. 校验非空路径 => 2. 排除库根及越界目标 => 3. 删除指定节点。
func RemovePathWithinRootSafely(root string, targetPath string) error {
	root = cleanResourcePath(root)
	targetPath = cleanResourcePath(targetPath)
	if root == "" || targetPath == "" {
		return fmt.Errorf("删除路径不能为空")
	}
	if strings.EqualFold(targetPath, root) || !fileops.IsSubPath(root, targetPath) {
		return fmt.Errorf("删除路径越界: %s", targetPath)
	}
	if err := os.RemoveAll(targetPath); err != nil {
		return fmt.Errorf("删除路径失败: %w", err)
	}
	return nil
}

// MoveFileToSnapshotSafely 将文件移动到快照目录。
// 职责：用应用内快照目录模拟可恢复删除，避免直接永久删除存档。
// 使用：DeleteSave 调用，删除真实存档前生成可恢复副本。
// 边界：只移动单个文件；目标快照已存在时返回冲突。
func MoveFileToSnapshotSafely(sourcePath string, snapshotRoot string, relativePath string) (string, error) {
	sourcePath = utils.CleanPath(sourcePath)
	snapshotRoot = utils.CleanPath(snapshotRoot)
	if !utils.FileExists(sourcePath) {
		return "", fmt.Errorf("源文件不存在: %s", sourcePath)
	}
	if snapshotRoot == "" {
		return "", fmt.Errorf("快照目录为空")
	}
	if strings.TrimSpace(relativePath) == "" {
		relativePath = filepath.Base(sourcePath)
	}
	snapshotPath := filepath.Join(snapshotRoot, filepath.FromSlash(filepath.ToSlash(relativePath)))
	if !fileops.IsSubPath(snapshotRoot, snapshotPath) {
		return "", fmt.Errorf("快照路径越界: %s", snapshotPath)
	}
	if pathExists(snapshotPath) {
		return "", fmt.Errorf("快照文件已存在: %s", snapshotPath)
	}
	if err := os.MkdirAll(filepath.Dir(snapshotPath), 0755); err != nil {
		return "", fmt.Errorf("创建快照目录失败: %w", err)
	}
	if err := os.Rename(sourcePath, snapshotPath); err != nil {
		if _, copyErr := CopyFileSafely(sourcePath, snapshotPath, relativePath); copyErr != nil {
			return "", fmt.Errorf("移动到快照失败: %w", err)
		}
		if removeErr := os.Remove(sourcePath); removeErr != nil {
			return "", fmt.Errorf("删除原文件失败: %w", removeErr)
		}
	}
	return snapshotPath, nil
}

// RemoveEmptyParents 向上清理空目录。
// 职责：从起始目录向同步根方向删除空目录，保持根目录本身不被删除。
// 使用：蓝图和 Mod 禁用后清理本次同步产生的空目录。
// 边界：遇到非空目录或越界目录立即停止；清理失败返回错误。
// 逻辑流：1. 按登记路径定位父目录 => 2. 逐级尝试移除空目录 => 3. 同步根处停止。
func RemoveEmptyParents(root string, startDir string) error {
	root = cleanResourcePath(root)
	current := cleanResourcePath(startDir)
	for root != "" && current != "" && !strings.EqualFold(current, root) && fileops.IsSubPath(root, current) {
		err := os.Remove(current)
		if err != nil {
			if os.IsNotExist(err) {
				current = filepath.Dir(current)
				continue
			}
			if isDirectoryNotEmptyError(err) {
				return nil
			}
			return fmt.Errorf("清理空目录失败: %w", err)
		}
		current = filepath.Dir(current)
	}
	return nil
}

// HashFile 计算文件 SHA256 与大小。
// 职责：为同步、冲突检测和安全删除提供统一文件指纹。
// 使用：CopyFileSafely、RemoveFileIfHashMatches 和测试调用。
// 边界：只读取普通文件；路径不存在或目录路径会返回错误。
func HashFile(path string) (string, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", 0, fmt.Errorf("打开文件失败: %w", err)
	}
	defer file.Close()

	hash := sha256.New()
	size, err := io.Copy(hash, file)
	if err != nil {
		return "", 0, fmt.Errorf("读取文件失败: %w", err)
	}
	return hex.EncodeToString(hash.Sum(nil)), size, nil
}

// copyFileContent 职责：在独占暂存目录中创建普通文件；使用：准备模组目录；边界：绝不截断已存在的目标。
func copyFileContent(sourcePath string, targetPath string) error {
	target, err := os.OpenFile(targetPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return fmt.Errorf("创建目标临时文件失败: %w", err)
	}
	return copyIntoTemporaryFile(sourcePath, target)
}

// copyIntoTemporaryFile 职责：通过已独占创建的文件句柄复制并检查关闭错误；使用：同卷暂存、整包复制和覆盖备份。
// 边界：接管并关闭目标句柄，不按路径重新打开或截断文件，不接受链接和非普通来源。
func copyIntoTemporaryFile(sourcePath string, target *os.File) (err error) {
	defer func() { err = errors.Join(err, target.Close()) }()
	info, err := os.Lstat(sourcePath)
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("源文件不存在或不是普通文件: %s", sourcePath)
	}
	source, err := os.Open(sourcePath)
	if err != nil {
		return fmt.Errorf("打开源文件失败: %w", err)
	}
	defer source.Close()
	if _, err := io.Copy(target, source); err != nil {
		return fmt.Errorf("复制文件内容失败: %w", err)
	}
	return nil
}

// isDirectoryNotEmptyError 判断目录非空错误。
// 职责：兼容 Windows 与类 Unix 的非空目录错误文案。
// 使用：RemoveEmptyParents 遇到非空目录时停止清理。
// 边界：只用于目录清理分支，不作为通用错误分类工具。
func isDirectoryNotEmptyError(err error) bool {
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "directory not empty") ||
		strings.Contains(message, "not empty") ||
		strings.Contains(message, "目录不是空的")
}

// pathExists 判断文件或目录是否存在。
// 职责：供文件 helper 在写入、移动和删除前做保守冲突检测。
// 使用：MovePathWithinRootSafely 与 MoveFileToSnapshotSafely 调用。
// 边界：访问失败且不是不存在时保守视为存在。
func pathExists(path string) bool {
	if _, err := os.Stat(path); err == nil {
		return true
	} else if os.IsNotExist(err) {
		return false
	}
	return true
}
