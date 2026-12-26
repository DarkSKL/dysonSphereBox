package pathops

// 文件职责：验证环境同步记录中的目标根和相对路径。
// 使用：模组归属、首次纳管、状态复核和蓝图迁移共用。
// 边界：保留历史 plugins 布局的严格匹配，不授予写入许可，不访问磁盘。

import (
	"io/fs"
	"path/filepath"
	"strings"

	environmentModel "DysonSphereBox/model/environment"
)

// MatchesSyncTarget 判断同步记录的目标路径是否仍位于当前目标根。
// 职责：兼容 Mod 目录型资源和蓝图单文件资源的相对路径规则差异。
// 使用：静默对账、状态复核和冲突处理在访问目标前调用。
// 边界：新记录必须从当前根完整还原文件路径；仅登记在 plugins 根的旧 Mod 可以补一级目录。
// 逻辑流：1. 校验原始相对路径 => 2. 按登记根严格匹配 => 3. 旧纳管记录从 plugins 下提取一级目录后再次精确匹配。
func MatchesSyncTarget(record environmentModel.EnvSyncedFile, currentRoot string) bool {
	relative := filepath.FromSlash(record.RelativePath)
	if !filepath.IsAbs(currentRoot) || !filepath.IsLocal(relative) || relative == "." || !fs.ValidPath(filepath.ToSlash(relative)) {
		return false
	}
	if SameRecordedPath(record.TargetRootPath, currentRoot) {
		return SameRecordedPath(record.TargetPath, filepath.Join(currentRoot, relative))
	}
	pluginsRoot := filepath.Join(currentRoot, "plugins")
	if record.Kind != "mod" || !SameRecordedPath(record.TargetRootPath, pluginsRoot) {
		return false
	}
	rel, err := filepath.Rel(pluginsRoot, record.TargetPath)
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return false
	}
	if SameRecordedPath(record.TargetPath, filepath.Join(pluginsRoot, relative)) {
		return true
	}
	modDir, _, hasChild := strings.Cut(filepath.ToSlash(rel), "/")
	return hasChild && SameRecordedPath(record.TargetPath, filepath.Join(pluginsRoot, modDir, relative))
}

// MatchesModRoot 职责：判断登记根是否为当前 BepInEx 或其历史 plugins 根。
// 使用：复核与禁用前核对 Mod 归属；边界：空根无效，具体文件仍须单独校验。
func MatchesModRoot(recorded, current string) bool {
	return current != "" && (SameRecordedPath(recorded, current) || SameRecordedPath(recorded, filepath.Join(current, "plugins")))
}

// BepInExRoot 职责：将标准 plugins 根统一为 BepInEx 根，兼容历史配置。
// 使用：Mod 纳管、启停与状态复核共用；边界：未配置时保留空值，不回退到工作目录。
func BepInExRoot(path string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	clean := filepath.Clean(path)
	if strings.EqualFold(filepath.Base(clean), "plugins") && strings.EqualFold(filepath.Base(filepath.Dir(clean)), "BepInEx") {
		return filepath.Dir(clean)
	}
	return clean
}

// SameRecordedPath 判断两个路径清理后是否相同。
// 职责：兼容 Windows 大小写路径比较，避免根目录变化误判。
// 使用：复核同步记录和禁用目标根时调用。
// 边界：按 filepath.Clean 再忽略大小写；空路径的授权检查必须由调用方另做。
func SameRecordedPath(left string, right string) bool {
	left = filepath.Clean(left)
	right = filepath.Clean(right)
	return strings.EqualFold(left, right)
}
