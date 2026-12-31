package domain

// 文件职责：识别并核对模组声明的 BepInEx 依赖。
// 使用：需求汇总和本机版本核验共用。
// 边界：只解释来源、框架身份和版本文本，不查询市场，不比较版本。

import (
	"strings"

	api "DysonSphereBox/apiDefinition/modDependence"
	"DysonSphereBox/constant/modDependence/source"
)

// FrameworkDependency 解析受支持的 BepInEx 依赖声明。
// 职责：核对来源和 key 一致性，提取用于去重和比较的身份。
// 使用：需求汇总和框架核验必须使用同一套身份规则。
// 边界：允许旧声明仅提供字段，版本文本无法解释时留给核验端给出兼容提示。
func FrameworkDependency(dependency api.RemoteModDependencyDTO) (owner, name, version string, ok bool) {
	if dependency.Source != "" && dependency.Source != source.ModSourceThunderstore {
		return "", "", "", false
	}
	owner, name, version = dependency.Namespace, dependency.Name, dependency.Version
	if key := strings.TrimSpace(dependency.Key); key != "" {
		parsed, valid := ParseThunderstoreKey(key)
		if !valid ||
			(owner != "" && !strings.EqualFold(owner, parsed.Namespace)) ||
			(name != "" && !strings.EqualFold(name, parsed.Name)) ||
			(version != "" && version != parsed.Version) {
			return "", "", "", false
		}
		owner, name, version = parsed.Namespace, parsed.Name, parsed.Version
	}
	return owner, name, version, IsBepInEx(owner, name)
}
