package r2modman

// 文件职责：定位 R2 SUBDIR 安装的逐包文件并保护共享布局。
// 使用：只读展示、文件计划与日志路径核验。
// 边界：只承认 plugins、patchers、monomod，core、STATE 和框架交回 r2modman 管理。

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/fileops"
)

// 职责：判断支持逐包文件归属的 R2 布局。使用：遍历与恢复共用。边界：共享配置和 core 不在直接操作范围。
func managedKind(kind string) bool {
	return kind == "plugins" || kind == "patchers" || kind == "monomod"
}

// 职责：识别历史禁用后缀。使用：包文件一致性检查及日志核验。边界：兼容旧文件的大小写形式。
func isDisabledFile(name string) bool { return strings.HasSuffix(strings.ToLower(name), ".old") }

// 职责：移除已验证的禁用后缀。使用：启用或检验启用目标。边界：调用方已确认该后缀存在。
func withoutDisabledSuffix(name string) string { return name[:len(name)-len(".old")] }

// delegatedPackage 职责：标识由 r2modman 管理的布局。使用：核验已启用依赖。边界：布局检查失败与已确认的委托布局分开处理。
type delegatedPackage string

// Error 职责：返回委托原因。使用：变更预检和只读警告。边界：提示用户在 r2modman 内管理。
func (reason delegatedPackage) Error() string { return string(reason) }

// 职责：检查模组是否属于框架、core 或逐文件 STATE 安装。使用：预检和日志保护。边界：不改变 R2 的框架检测逻辑和用户文件。
func checkPackageProtection(root, name string) error {
	if !validPackageName(name) {
		return fmt.Errorf("模组标识无效")
	}
	owner, pkg, ok := strings.Cut(name, "-")
	if !ok || owner == "" || pkg == "" {
		return fmt.Errorf("模组标识缺少作者或包名")
	}
	if domain.IsBepInEx(owner, pkg) || strings.Contains(strings.ToLower(pkg), "bepinex") {
		return delegatedPackage("加载器或框架包请在 r2modman 中管理")
	}
	for _, relative := range []string{"BepInEx/core/" + name, "_state/" + name + "-state.yml"} {
		path, err := safeProfilePath(root, relative)
		if err != nil {
			return err
		}
		if _, err := os.Lstat(path); err == nil {
			return delegatedPackage("此包使用 core 或逐文件安装状态，请在 r2modman 中管理")
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// 职责：核验清单中已启用的依赖仍有一致的独立包文件。使用：启用依赖图。边界：委托布局沿用 r2modman 清单，盒子不读写其包文件。
func verifyEnabledPackage(root string, mod Mod) error {
	_, err := packageFiles(root, mod)
	var delegated delegatedPackage
	if errors.As(err, &delegated) {
		return nil
	}
	return err
}

// 职责：列出 R2 独立包在各受管分类中的根目录。使用：计划或恢复逐包文件核对。边界：包名必须已经过校验。
func packageDirectories(name string) []string {
	return []string{"BepInEx/plugins/" + name, "BepInEx/patchers/" + name, "BepInEx/monomod/" + name}
}

// 职责：找到被明确归属的文件并核对 R2 状态。使用：只读扫描及写入计划。边界：后缀混合的整包只能由待恢复日志核验。
func packageFiles(root string, mod Mod) ([]string, error) {
	if err := checkPackageProtection(root, mod.Name); err != nil {
		return nil, err
	}
	var files []string
	err := walkProfileFiles(root, packageDirectories(mod.Name), func(relative string) error {
		if isDisabledFile(relative) == mod.Enabled {
			return fmt.Errorf("文件后缀与 R2 清单状态不一致，请先在 r2modman 中修复：%s", relative)
		}
		files = append(files, relative)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("未找到支持直接管理的独立包文件")
	}
	return files, nil
}

// 职责：逐目录列出可核验的普通文件。使用：包布局和旧日志清点。边界：不跟随链接或共享目录，大小写等价路径只允许一个。
func walkProfileFiles(root string, directories []string, visit func(string) error) error {
	seen := make(map[string]bool)
	for _, relative := range directories {
		path, err := safeProfilePath(root, relative)
		if err != nil {
			return err
		}
		if err := validateObjectType(path, true); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return err
		}
		err = filepath.WalkDir(path, func(name string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, err := filepath.Rel(root, name)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if err := validateRelativePath(rel); err != nil {
				return err
			}
			key := modKey(rel)
			if len(seen) >= fileops.MaxZipEntries || seen[key] {
				return fmt.Errorf("模组包含过多或同名路径：%s", rel)
			}
			seen[key] = true
			if entry.Type() == os.ModeDir {
				return nil
			}
			if !entry.Type().IsRegular() {
				return fmt.Errorf("模组包含链接或特殊文件：%s", rel)
			}
			return visit(rel)
		})
		if err != nil {
			return err
		}
	}
	return nil
}
