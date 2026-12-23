package environment

// 文件职责：统一本机与市场 Mod 压缩包解压后的体检、清理和入库选名。
// 使用：两种导入入口安全解压到独立临时目录后调用。
// 边界：只清理临时解压目录中的系统垃圾，不改写原压缩包、资源库或游戏目录。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"DysonSphereBox/helper/modDependence/packagecheck"
)

// ModLibraryItemID 职责：按既有扫描规则返回一级库项编号；使用：目录缺失时查询遗留登记；边界：编号只用于索引查询，不授予文件权限。
func ModLibraryItemID(name string) string {
	return stableIDFromPath("mod", name)
}

// PrepareModImportDir 职责：为本机和论坛导入准备模组目录。使用：传入独立解压目录与原 ZIP 路径。
// 边界：沿用普通外壳、压缩包名、Mod 的回退顺序，不读取市场信息。
func PrepareModImportDir(extractRoot, sourceZipPath string) (string, string, ModPackageInspection, error) {
	return PrepareModImportDirWithTitle(extractRoot, sourceZipPath, "")
}

// PrepareModImportDirWithTitle 职责：体检并清理解压目录，为市场导入选择候选目录名。
// 使用：市场传入资源标题，无根清单的合集优先用标题，其他包只在外壳和压缩包名均不可用时用标题。
// 边界：禁止传入用户原目录，临时目录由调用方回收；旧名复用与同名避让仍由市场决定。
// 逻辑流：统一体检 => 移除系统垃圾 => 剥离普通单目录外壳 => 按包级清单和布局选名。
func PrepareModImportDirWithTitle(extractRoot, sourceZipPath, preferredTitle string) (string, string, ModPackageInspection, error) {
	layout, err := inspectDiskLayout(extractRoot)
	inspection := layout.inspection
	if err != nil {
		return "", "", inspection, err
	}
	err = filepath.WalkDir(extractRoot, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == extractRoot || !packagecheck.IsGarbagePath(entry.Name()) {
			return nil
		}
		if err := os.RemoveAll(path); err != nil {
			return err
		}
		if entry.IsDir() {
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		return "", "", inspection, fmt.Errorf("清理解压目录中的系统文件失败: %w", err)
	}

	sourceDir := filepath.Join(extractRoot, filepath.FromSlash(layout.prefix))
	titleName := modImportTitleName(preferredTitle)
	var targetName string
	if inspection.IsMultiMod && len(inspection.Manifest) == 0 {
		targetName = titleName
	}
	if targetName == "" && layout.prefix != "" {
		targetName = modImportDirectoryName(filepath.Base(sourceDir))
	}
	if targetName == "" {
		targetName = modImportDirectoryName(strings.TrimSuffix(filepath.Base(sourceZipPath), filepath.Ext(sourceZipPath)))
	}
	return sourceDir, firstNonEmpty(targetName, titleName, "Mod"), inspection, nil
}

// modImportTitleName 职责：限制市场标题长度并识别不可用的标题。使用：仅在生成候选目录名时调用。
// 边界：临时前缀、纯非法字符和清理后变成系统垃圾名的标题均回退，不改写展示标题。
func modImportTitleName(title string) string {
	title = strings.TrimSpace(title)
	if chars := []rune(title); len(chars) > 80 {
		title = string(chars[:80])
	}
	if strings.HasPrefix(strings.ToLower(title), ".dsbox") || strings.TrimFunc(title, func(r rune) bool {
		return r == '.' || unicode.IsSpace(r) || invalidModImportRune(r)
	}) == "" {
		return ""
	}
	name := modImportDirectoryName(title)
	if packagecheck.IsGarbagePath(name) {
		return ""
	}
	return name
}

// invalidModImportRune 职责：识别目录名中的禁用字符。使用：标题可用性判断与统一净化共用。
// 边界：除控制字符和 Windows 非法字符外，同时排除可能触发路径展开的美元符号。
func invalidModImportRune(r rune) bool {
	return unicode.IsControl(r) || strings.ContainsRune(`<>:"/\|?*$`, r)
}

// modImportDirectoryName 职责：净化来自压缩包、外壳或市场标题的 Windows 一级目录名。
// 使用：导入准备时处理候选名称；边界：保留设备名、临时目录及布局桶名返回空，交由上层回退。
func modImportDirectoryName(name string) string {
	name = strings.Map(func(r rune) rune {
		if invalidModImportRune(r) {
			return '_'
		}
		return r
	}, strings.TrimSpace(name))
	name = strings.TrimRight(name, ". ")
	if isTemporaryEnvironmentDir(name) || strings.HasPrefix(strings.ToLower(name), ".dsbox-") || packagecheck.IsGarbagePath(name) {
		return ""
	}
	name = safePackageDir(name)
	// 部分 Windows 版本允许带扩展名的设备名，便携库仍须兼容其它系统版本。
	stem, _, _ := strings.Cut(name, ".")
	if !filepath.IsLocal(strings.TrimRight(stem, " ")) || isNamedBucket(name) || strings.EqualFold(name, "BepInExPack") {
		return ""
	}
	return name
}
