package environment

// 文件职责：清理环境管理中断后遗留的临时文件和临时目录。
// 使用：环境管理服务在应用启动或进入环境页恢复 pending/running 操作时调用。
// 边界：只删除明确属于环境管理的 .dsbox 临时痕迹和 import-tmp，不删除用户资源、不访问数据库、不决定 operation 状态。

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/utils"
)

// TemporaryCleanupTarget 描述一次环境临时文件清理范围。
// 职责：只接收从中断操作推导出的类型和路径；使用：环境启动恢复；边界：模组游戏目录和客户端镜像只接受登记恢复。
type TemporaryCleanupTarget struct {
	// ModImportTemp 职责：保存显式中断模组导入的专用工作目录；使用：回收导入半成品；边界：不扫描模组资源目录。
	ModImportTemp string
	// BlueprintLibrary 职责：保存蓝图库根；使用：清理中断的文本写入目录；边界：仅在有蓝图恢复时传入。
	BlueprintLibrary string
	// BlueprintRoot 职责：保存当前真实蓝图根目录；使用：清理蓝图临时文件；边界：未确认或没有相关操作时留空。
	BlueprintRoot string
	// SaveRoot 职责：保存当前真实存档根目录；使用：清理存档临时文件；边界：未确认或没有相关操作时留空。
	SaveRoot string
	// ProtectedModRoots 职责：排除模组镜像和游戏模组目录；使用：防止其它资源根重叠时误清理；边界：这些根及其子目录不进入扫描。
	ProtectedModRoots []string
}

// TemporaryCleanupSummary 描述临时文件清理结果。
// 职责：记录已清理路径、失败路径和参与扫描的根目录，供 operation 详情和测试断言使用。
// 使用：恢复流程写入 environment_operations.detail_json。
// 边界：只包含路径摘要，不包含文件内容。
type TemporaryCleanupSummary struct {
	// RemovedPaths 职责：保存成功删除的临时路径；使用：恢复日志和测试断言；边界：可能为空。
	RemovedPaths []string `json:"removedPaths"`
	// FailedPaths 职责：保存删除失败的临时路径和原因；使用：恢复失败诊断；边界：失败不代表所有恢复失败。
	FailedPaths []string `json:"failedPaths"`
	// RetainedPaths 职责：列出缺少可执行凭据的首次纳管暂存；使用：恢复历史诊断；边界：保留原样且不阻止历史操作收尾。
	RetainedPaths []string `json:"retainedPaths,omitempty"`
	// ScannedRoots 职责：保存参与扫描的根目录；使用：诊断恢复覆盖范围；边界：只记录传入且存在的目录。
	ScannedRoots []string `json:"scannedRoots"`
}

// CleanupInterruptedTemporaryFiles 清理已指定类型的遗留工作目录和临时文件。
// 职责：在各类型自己的根下处理既有临时格式；使用：环境恢复；边界：不通过后缀或目录名回收模组库和游戏模组文件。
func CleanupInterruptedTemporaryFiles(target TemporaryCleanupTarget) TemporaryCleanupSummary {
	summary := TemporaryCleanupSummary{
		RemovedPaths: []string{},
		FailedPaths:  []string{},
		ScannedRoots: []string{},
	}
	removeModImportTemporaryDirectory(target.ModImportTemp, target.ProtectedModRoots, &summary)
	protected := target.ProtectedModRoots
	if modTemp := cleanResourcePath(target.ModImportTemp); modTemp != "" {
		// 模组恢复保留下来的暂存不能再被重叠的蓝图或存档根按文件名清理。
		protected = append(slices.Clone(protected), modTemp)
	}
	cleanupWriteTemporaryDirsUnderRoot(target.BlueprintLibrary, protected, &summary)
	if target.SaveRoot != "" {
		removeKnownTemporaryDirectory(filepath.Join(target.SaveRoot, ".dsbox-tmp"), protected, &summary)
	}
	cleanupTemporaryFilesUnderRoot(target.BlueprintRoot, protected, &summary)
	cleanupTemporaryFilesUnderRoot(target.SaveRoot, protected, &summary)
	return summary
}

// intersectsProtectedModRoot 职责：识别与模组目录重叠的扫描或递归清理目标；使用：多种资源根重叠时；边界：不访问文件系统。
func intersectsProtectedModRoot(path string, protected []string, recursive bool) bool {
	for _, root := range protected {
		if root != "" && (fileops.IsSubPath(root, path) || recursive && fileops.IsSubPath(path, root)) {
			return true
		}
	}
	return false
}

// removeKnownTemporaryDirectory 删除固定命名的环境管理临时目录。
// 职责：删除存档等资源的 .dsbox-tmp 目录树。
// 使用：CleanupInterruptedTemporaryFiles 调用。
// 边界：路径不存在或为空直接跳过；不接受任意目录名作为清理目标。
func removeKnownTemporaryDirectory(path string, protected []string, summary *TemporaryCleanupSummary) {
	path = utils.CleanPath(path)
	if path == "" || intersectsProtectedModRoot(path, protected, true) {
		return
	}
	base := strings.ToLower(filepath.Base(path))
	if base != ".dsbox-tmp" {
		summary.FailedPaths = append(summary.FailedPaths, fmt.Sprintf("%s: 非环境临时目录", path))
		return
	}
	if !safeRecoveryDirectory(path) {
		return
	}
	if err := os.RemoveAll(path); err != nil {
		summary.FailedPaths = append(summary.FailedPaths, fmt.Sprintf("%s: %v", path, err))
		return
	}
	summary.RemovedPaths = append(summary.RemovedPaths, path)
}

// removeModImportTemporaryDirectory 职责：清理模组导入暂存并记录不可用的路径；使用：中断的模组导入或首次同步；边界：仅已确认不存在的目录可静默跳过。
func removeModImportTemporaryDirectory(path string, protected []string, summary *TemporaryCleanupSummary) {
	path = cleanResourcePath(path)
	if path == "" || intersectsProtectedModRoot(path, protected, true) {
		return
	}
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Base(path), "import-tmp") {
		summary.FailedPaths = append(summary.FailedPaths, fmt.Sprintf("%s: 模组导入暂存路径无效", path))
		return
	}
	identity, err := modImportRecoveryIdentity(path)
	if err != nil {
		summary.FailedPaths = append(summary.FailedPaths, fmt.Sprintf("%s: %v", path, err))
		return
	}
	if identity == "" {
		return
	}
	removed, retained, err := removeVerifiedModImportTemp(path, identity)
	summary.RetainedPaths = append(summary.RetainedPaths, retained...)
	if err != nil {
		summary.FailedPaths = append(summary.FailedPaths, fmt.Sprintf("%s: %v", path, err))
	} else if removed {
		summary.RemovedPaths = append(summary.RemovedPaths, path)
	}
}

// modImportRecoveryIdentity 职责：区分目录缺失与占位、访问错误或目录链接；使用：清理前后的路径复核；边界：从最近存在的父目录确认缺失路径未经过链接。
func modImportRecoveryIdentity(path string) (string, error) {
	for ancestor := path; ; ancestor = filepath.Dir(ancestor) {
		entry, err := os.Lstat(ancestor)
		if os.IsNotExist(err) && filepath.Dir(ancestor) != ancestor {
			continue
		}
		if err != nil {
			return "", err
		}
		if !entry.IsDir() {
			return "", fmt.Errorf("模组暂存路径包含链接或非目录对象：%s", ancestor)
		}
		id, err := fileops.FileIdentity(ancestor)
		if err != nil {
			return "", err
		}
		resolved, err := filepath.EvalSymlinks(ancestor)
		if err != nil {
			return "", err
		}
		if !strings.EqualFold(ancestor, resolved) {
			return "", fmt.Errorf("模组暂存路径经过链接：%s", ancestor)
		}
		if ancestor != path {
			return "", nil
		}
		return id, nil
	}
}

// removeVerifiedModImportTemp 职责：复核暂存内容和对象身份，再经固定的父目录删除；使用：仅模组导入恢复；边界：路径被替换时保留现场。
func removeVerifiedModImportTemp(path, identity string) (bool, []string, error) {
	parentPath := filepath.Dir(path)
	parent, err := os.OpenRoot(parentPath)
	if err != nil {
		return false, nil, err
	}
	defer parent.Close()
	retained, checkErr := checkLegacyModImportStages(path)
	current, err := modImportRecoveryIdentity(path)
	if err != nil || current == "" {
		return false, nil, err
	}
	if current != identity {
		return false, nil, fmt.Errorf("模组暂存目录在检查期间已被替换")
	}
	if checkErr != nil {
		return false, retained, checkErr
	}
	if len(retained) > 0 {
		return false, retained, nil
	}
	anchored, err := parent.Stat(".")
	if err != nil {
		return false, nil, err
	}
	actual, err := os.Lstat(parentPath)
	if err != nil {
		return false, nil, err
	}
	if !os.SameFile(anchored, actual) {
		return false, nil, fmt.Errorf("模组暂存的父目录在检查期间已被替换")
	}
	if err := parent.RemoveAll(filepath.Base(path)); err != nil {
		return false, nil, err
	}
	return true, nil, nil
}

// checkLegacyModImportStages 职责：保护可能包含原件的库项暂存；使用：中断导入清理前；边界：没有首次纳管凭据时仅报告保留路径。
func checkLegacyModImportStages(root string) ([]string, error) {
	var retained []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := strings.ToLower(entry.Name())
		if strings.HasPrefix(name, modInitialSyncStagePrefix) {
			retained = append(retained, path)
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.IsDir() {
			return nil
		}
		if strings.HasPrefix(name, modImportCopyPrefix) {
			return filepath.SkipDir
		}
		if !strings.HasPrefix(name, ".dsbox-write-mod-") {
			return nil
		}
		children, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		if len(children) > 0 {
			return fmt.Errorf("旧版模组发布暂存可能包含原件，已保留：%s。请核对后移出暂存区", path)
		}
		return filepath.SkipDir
	})
	return retained, err
}

// safeRecoveryDirectory 职责：确认类型恢复目录是实际的普通目录；使用：遍历或递归清理之前；边界：父路径和末级均禁止链接跳转。
func safeRecoveryDirectory(root string) bool {
	if !filepath.IsAbs(root) {
		return false
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() {
		return false
	}
	if _, err := fileops.FileIdentity(root); err != nil {
		return false
	}
	resolved, err := filepath.EvalSymlinks(root)
	return err == nil && strings.EqualFold(filepath.Clean(root), filepath.Clean(resolved))
}

// cleanupTemporaryFilesUnderRoot 遍历指定根目录并删除环境管理临时文件。
// 职责：清理 .dsbox.tmp 和 .dsbox-part 后缀文件，防止半写入文件出现在用户视图或后续复制中。
// 使用：CleanupInterruptedTemporaryFiles 对蓝图和存档根目录调用。
// 边界：只删除文件，不删除业务目录；遇到访问错误时继续扫描。
func cleanupTemporaryFilesUnderRoot(root string, protected []string, summary *TemporaryCleanupSummary) {
	root = utils.CleanPath(root)
	if root == "" || intersectsProtectedModRoot(root, protected, false) {
		return
	}
	if !safeRecoveryDirectory(root) {
		return
	}
	summary.ScannedRoots = append(summary.ScannedRoots, root)
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil || path == root {
			return nil
		}
		if intersectsProtectedModRoot(path, protected, false) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			if entry.Name() == ".dsbox-tmp" {
				removeKnownTemporaryDirectory(path, protected, summary)
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() || !isRecoveryTemporaryFile(entry.Name()) {
			return nil
		}
		if !fileops.IsSubPath(root, path) {
			summary.FailedPaths = append(summary.FailedPaths, fmt.Sprintf("%s: 临时文件越界", path))
			return nil
		}
		if err := os.Remove(path); err != nil {
			summary.FailedPaths = append(summary.FailedPaths, fmt.Sprintf("%s: %v", path, err))
			return nil
		}
		summary.RemovedPaths = append(summary.RemovedPaths, path)
		return nil
	})
}

// cleanupWriteTemporaryDirsUnderRoot 遍历指定目录树并清理环境管理遗留的 .dsbox-write-* 临时目录。
// 职责：回收蓝图快速导入等文本写入流程异常中断后残留在 AppData/blueprints 下的临时目录。
// 使用：CleanupInterruptedTemporaryFiles 对 AppData/blueprints 调用。
// 边界：严格只删除前缀为 .dsbox-write- 且位于 root 内的目录，绝不删除任何用户文件或普通目录；遇到访问错误继续扫描其余项。
func cleanupWriteTemporaryDirsUnderRoot(root string, protected []string, summary *TemporaryCleanupSummary) {
	root = utils.CleanPath(root)
	if root == "" || intersectsProtectedModRoot(root, protected, false) {
		return
	}
	if !safeRecoveryDirectory(root) {
		return
	}
	summary.ScannedRoots = append(summary.ScannedRoots, root)
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil || path == root {
			return nil
		}
		if !entry.IsDir() {
			return nil
		}
		if intersectsProtectedModRoot(path, protected, false) {
			return filepath.SkipDir
		}
		if !isRecoveryWriteTemporaryDir(entry.Name()) || intersectsProtectedModRoot(path, protected, true) {
			return nil
		}
		if !fileops.IsSubPath(root, path) {
			summary.FailedPaths = append(summary.FailedPaths, fmt.Sprintf("%s: 临时目录越界", path))
			return filepath.SkipDir
		}
		if err := os.RemoveAll(path); err != nil {
			summary.FailedPaths = append(summary.FailedPaths, fmt.Sprintf("%s: %v", path, err))
			return filepath.SkipDir
		}
		summary.RemovedPaths = append(summary.RemovedPaths, path)
		return filepath.SkipDir
	})
}

// isRecoveryTemporaryFile 判断文件是否属于环境管理中断写入临时文件。
// 职责：统一 .dsbox.tmp 和 .dsbox-part 后缀判断。
// 使用：cleanupTemporaryFilesUnderRoot 调用。
// 边界：只按文件名判断，不读取文件内容。
func isRecoveryTemporaryFile(name string) bool {
	lowerName := strings.ToLower(name)
	return strings.HasSuffix(lowerName, ".dsbox.tmp") || strings.HasSuffix(lowerName, ".dsbox-part")
}

// isRecoveryWriteTemporaryDir 判断目录是否属于环境管理文本写入中断遗留的临时目录。
// 职责：严格匹配 .dsbox-write- 前缀，确保清理流程只回收环境管理自建临时目录。
// 使用：cleanupWriteTemporaryDirsUnderRoot 调用。
// 边界：只按目录名前缀判断，不匹配普通目录或其它隐藏目录。
func isRecoveryWriteTemporaryDir(name string) bool {
	return strings.HasPrefix(strings.ToLower(name), ".dsbox-write-")
}
