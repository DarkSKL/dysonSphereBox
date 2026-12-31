package environment

// 文件职责：从同一模组扫描摘要生成现有列表、详情和持久化字段。
// 使用：环境资源库查询、导入和同步。
// 边界：对外 DTO 保留在原包中，投影不读文件、不访问数据库。

import (
	"encoding/json"
	"fmt"

	eh "DysonSphereBox/helper/environment"
	em "DysonSphereBox/model/environment"
)

// modProjection 职责：将模组扫描摘要映射至环境层的数据形状；使用：对应列表、详情和库索引；边界：不推断归属或启用状态。
type modProjection eh.ModResource

// record 职责：生成模组库索引字段；使用：登记或重新同步时调用；边界：状态和来源由调用方决定。
func (mod modProjection) record(state, sourceType string) em.EnvItem {
	return em.EnvItem{
		ID:          mod.ID,
		Kind:        "mod",
		Name:        mod.Name,
		State:       state,
		SourceType:  sourceType,
		LibraryPath: mod.LibraryPath,
		SizeBytes:   mod.SizeBytes,
	}
}

// listItem 职责：生成模组卡片所需的扫描字段；使用：列表查询；边界：列表不携带原始清单 JSON。
func (mod modProjection) listItem() EnvironmentModItem {
	return EnvironmentModItem{
		ID:          mod.ID,
		Name:        mod.Name,
		Version:     mod.Version,
		Author:      mod.Author,
		Description: mod.Description,
		State:       mod.State,
		SizeBytes:   mod.SizeBytes,
		UpdatedAt:   mod.UpdatedAt,
		LibraryPath: mod.LibraryPath,
		Supported:   mod.Supported,
		Warning:     mod.Warning,
		ModPackage:  mod.ModPackage,
	}
}

// detail 职责：在扫描字段上补充依赖、网址和原始清单；使用：模组详情；边界：不查询远端市场或依赖安装状态。
func (mod modProjection) detail() (EnvironmentModDetail, error) {
	manifest := modManifest(mod.Manifest)
	raw, err := manifest.formattedJSON()
	if err != nil {
		return EnvironmentModDetail{}, err
	}
	return EnvironmentModDetail{
		ID:           mod.ID,
		Name:         mod.Name,
		Version:      mod.Version,
		Author:       mod.Author,
		Description:  mod.Description,
		WebsiteURL:   manifest.text("website_url"),
		Dependencies: manifest.dependencies(),
		LibraryPath:  mod.LibraryPath,
		Supported:    mod.Supported,
		Warning:      mod.Warning,
		RawManifest:  raw,
		ModPackage:   mod.ModPackage,
	}, nil
}

// modManifest 职责：解释已解析清单的展示字段；使用：详情投影；边界：不更改原始清单和依赖数据。
type modManifest map[string]interface{}

// formattedJSON 职责：生成用于查看的清单 JSON；使用：详情中的原始信息字段；边界：缺少清单仍显示空对象，序列化错误上抛。
func (manifest modManifest) formattedJSON() (string, error) {
	if len(manifest) == 0 {
		return "{}", nil
	}
	content, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return "", fmt.Errorf("序列化 Mod manifest 失败: %w", err)
	}
	return string(content), nil
}

// dependencies 职责：兼容字符串数组及包含对象的依赖数组；使用：详情依赖列表；边界：未识别的字段保留可读值。
func (manifest modManifest) dependencies() []EnvironmentModDependency {
	dependencies := []EnvironmentModDependency{}
	switch values := manifest["dependencies"].(type) {
	case nil:
	case []string:
		for _, name := range values {
			dependencies = append(dependencies, EnvironmentModDependency{Name: name})
		}
	case []interface{}:
		for _, entry := range values {
			var dependency EnvironmentModDependency
			if fields, ok := entry.(map[string]interface{}); ok {
				data := modManifest(fields)
				dependency.Name = data.text("name", "id", "package", "dependency")
				dependency.Version = data.text("version", "version_number", "versionNumber")
			}
			if dependency.Name == "" {
				dependency.Name = fmt.Sprint(entry)
			}
			dependencies = append(dependencies, dependency)
		}
	default:
		dependencies = append(dependencies, EnvironmentModDependency{Name: fmt.Sprint(values)})
	}
	return dependencies
}

// text 职责：按优先级读取清单字符串；使用：网址和依赖字段；边界：空值与其他类型均跳过。
func (manifest modManifest) text(keys ...string) string {
	for _, key := range keys {
		if value, ok := manifest[key].(string); ok && value != "" {
			return value
		}
	}
	return ""
}
