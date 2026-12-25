package thunderstoreview

// 文件职责：维护市场筛选和规范包 key 生成规则。
// 使用：市场列表、更新与安装目录。
// 边界：框架和 Tools 仅从市场列表隐藏，精确查询仍可读取历史包。

import (
	"fmt"
	"strings"

	ts "DysonSphereBox/apiDefinition/modDependence/thunderstore"
	"DysonSphereBox/helper/modDependence/engine/domain"
)

// IsExternalOrFrameworkPackage 职责：判断框架或工具是否应从市场隐藏。使用：市场与更新列表。边界：不影响精确版本查询。
func IsExternalOrFrameworkPackage(pkg ts.Package) bool {
	if domain.IsBepInEx(pkg.Owner, pkg.Name) {
		return true
	}
	for _, category := range pkg.Categories {
		if strings.EqualFold(strings.TrimSpace(category), "Tools") {
			return true
		}
	}
	return false
}

// PackageKey 职责：使用来源字段生成稳定版本 key。使用：市场和已安装组件关联。边界：不从索引展示文本反推作者或版本。
func PackageKey(pkg ts.Package, version ts.Version) string {
	return fmt.Sprintf("thunderstore:%s:%s:%s", pkg.Owner, pkg.Name, version.VersionNumber)
}

// 职责：由实际作者和名称构造可匹配的来源前缀。使用：依赖解析及来源 ID。边界：不使用可能缺失或不一致的 FullName。
func fullName(pkg ts.Package) string { return pkg.Owner + "-" + pkg.Name }
