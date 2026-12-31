package resolve

// 文件职责：从已解析的模组组件汇总 BepInEx 依赖声明。
// 使用：安装入口在框架就绪检查前提取主包及间接依赖的要求。
// 边界：只收集声明，不查目录、不添加框架组件，不比较包装与 DLL 版本。

import (
	"strings"

	api "DysonSphereBox/apiDefinition/modDependence"
	"DysonSphereBox/helper/modDependence/engine/domain"
)

// FrameworkRequirements 汇总主包及依赖组件声明的 BepInEx 要求。
// 职责：按来源包身份和版本去重，保留首次出现的原始 DTO。
// 使用：传入解析完成的全部组件，包括复用的间接依赖。
// 边界：不同别名及不同版本各自保留，比较策略交给框架状态检查。
func FrameworkRequirements(components []domain.Component) []api.RemoteModDependencyDTO {
	var requirements []api.RemoteModDependencyDTO
	seen := make(map[[3]string]struct{})
	for _, component := range components {
		for _, dep := range component.Dependencies {
			owner, name, version, ok := domain.FrameworkDependency(dep)
			if !ok {
				continue
			}
			key := [3]string{strings.ToLower(owner), strings.ToLower(name), version}
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			requirements = append(requirements, dep)
		}
	}
	return requirements
}
