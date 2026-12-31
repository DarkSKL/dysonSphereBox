package environment

// 文件职责：统一整合包清单和环境依赖检查使用的作者、名称、版本比较。
// 使用：解析依赖声明并核对内置组件、本机库、游戏目录与安装记录。
// 边界：仅将声明的版本视为最低要求，明确不同的作者不能互相替代，不执行下载或安装。

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"unicode"

	"github.com/Masterminds/semver/v3"
)

// ModRequirement 职责：表示依赖或已知组件的身份。使用：包内排除与跨来源检查共用。边界：无法确认的字段保持为空。
type ModRequirement struct {
	// Owner 职责：标识作者。使用：区分同名组件。边界：任一方缺失时按名称和版本匹配。
	Owner string
	// Name 职责：标识组件名。使用：定位候选。边界：空名称不参与匹配。
	Name string
	// Version 职责：记录最低要求或实际版本。使用：核对候选是否达标。边界：缺少实际版本时无法核实版本要求。
	Version string
	// compound 职责：保留连字符格式中的完整作者与包名拼写；使用：依赖匹配；边界：无法唯一拆分时借助实际清单确认。
	compound string
}

// ParseModRequirement 职责：解析 Thunderstore 键和作者-名称-版本形式。使用：清单、安装记录与外部依赖输入。
// 边界：保留短名和原始大小写，不把名称中的连字符误当作版本；允许版本带预发布后缀。
func ParseModRequirement(raw string) ModRequirement {
	value := strings.TrimSpace(raw)
	if source, rest, ok := strings.Cut(value, ":"); ok && strings.EqualFold(source, "thunderstore") {
		value = rest
	}
	if owner, rest, ok := strings.Cut(value, ":"); ok {
		name, version, _ := strings.Cut(rest, ":")
		return ModRequirement{Owner: strings.TrimSpace(owner), Name: strings.TrimSpace(name), Version: strings.TrimSpace(version)}
	}
	compound, version := splitRequirementVersion(value)
	owner, name, hasOwner := strings.Cut(compound, "-")
	if !hasOwner {
		return ModRequirement{Name: compound, Version: version}
	}
	return ModRequirement{Owner: strings.TrimSpace(owner), Name: strings.TrimSpace(name), Version: version, compound: strings.ToLower(compound)}
}

// splitRequirementVersion 职责：从传统作者-包名-版本字符串识别版本后缀；使用：依赖解析；边界：保留作者或包名中的连字符。
func splitRequirementVersion(value string) (string, string) {
	var fallback int
	for at, char := range value {
		if char != '-' || !strings.Contains(value[:at], "-") {
			continue
		}
		suffix := strings.TrimLeft(strings.TrimSpace(value[at+1:]), "vV")
		if suffix == "" || suffix[0] < '0' || suffix[0] > '9' {
			continue
		}
		core, _, _ := strings.Cut(suffix, "-")
		core, _, _ = strings.Cut(core, "+")
		if strings.Count(core, ".") == 2 {
			if _, err := semver.NewVersion(suffix); err == nil {
				return strings.TrimSpace(value[:at]), strings.TrimSpace(value[at+1:])
			}
		}
		if numericModVersion(suffix) != nil {
			fallback = at
		}
	}
	if fallback > 0 {
		return strings.TrimSpace(value[:fallback]), strings.TrimSpace(value[fallback+1:])
	}
	return value, ""
}

// 职责：读取单份清单并兼容 UTF-8 BOM。使用：库和游戏目录共用；边界：损坏的 JSON 不提供身份信息，不影响无清单模组。
func decodeModManifest(raw []byte) map[string]interface{} {
	var manifest map[string]interface{}
	if json.Unmarshal(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf}), &manifest) != nil {
		return nil
	}
	return manifest
}

// manifestRequirement 职责：从同一份清单提取三个身份字段。使用：包级展示和依赖识别。边界：不推断作者或跨清单补值。
func manifestRequirement(manifest map[string]interface{}) ModRequirement {
	return ModRequirement{
		Owner:   strings.TrimSpace(firstNonEmpty(stringFromManifest(manifest, "author"), stringFromManifest(manifest, "namespace"))),
		Name:    strings.TrimSpace(stringFromManifest(manifest, "name")),
		Version: strings.TrimSpace(firstNonEmpty(stringFromManifest(manifest, "version_number"), stringFromManifest(manifest, "version"))),
	}
}

// isDependencyLayoutDir 职责：识别框架和布局目录。使用：回溯清单目录并校验作者。边界：这些目录不能作为作者证据。
func isDependencyLayoutDir(name string) bool {
	return isNamedBucket(name) || strings.EqualFold(name, "BepInExPack")
}

// manifestRequirementWithDir 职责：用标准 Thunderstore 目录名补足清单缺失的作者。
// 使用：仅用于内置依赖和本机候选核对；边界：清单作者优先，自定义目录不能改写名称、版本或包级展示信息。
// 逻辑流：读取清单 => 尝试去掉同版后缀 => 核对完整模组名 => 校验作者前缀。
func manifestRequirementWithDir(manifest map[string]interface{}, dirName string) ModRequirement {
	id := manifestRequirement(manifest)
	dirName = strings.TrimSpace(dirName)
	if id.Owner != "" || id.Name == "" || dirName == "" || isDependencyLayoutDir(dirName) {
		return id
	}
	cutSuffix := func(name, suffix string) (string, bool) {
		start := len(name) - len(suffix)
		if start > 0 && strings.EqualFold(name[start:], suffix) {
			return name[:start], true
		}
		return name, false
	}
	if id.Version != "" {
		var ok bool
		if dirName, ok = cutSuffix(dirName, "-"+id.Version); !ok {
			dirName, _ = cutSuffix(dirName, "-v"+strings.TrimLeft(id.Version, "vV"))
		}
	}
	owner, ok := cutSuffix(dirName, "-"+id.Name)
	if ok && !strings.HasPrefix(owner, "-") && !strings.HasSuffix(owner, "-") &&
		strings.IndexFunc(owner, unicode.IsSpace) < 0 && !isDependencyLayoutDir(owner) {
		id.Owner = owner
	}
	return id
}

// numericModVersion 职责：规范点分无符号数字版本。使用：语义版本解析失败后校验全部数字段。
// 边界：任一空段或非数字段使整个版本不可比较；忽略前导零和末尾零段，保留十进制文本避免整数溢出。
func numericModVersion(version string) []string {
	parts := strings.Split(version, ".")
	for i, part := range parts {
		if part == "" || strings.Trim(part, "0123456789") != "" {
			return nil
		}
		parts[i] = strings.TrimLeft(part, "0")
	}
	for len(parts) > 1 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

// compareModVersions 职责：比较两个模组版本，返回大小关系和能否比较。使用：最低版本检查与框架要求汇总共用。
// 边界：优先遵守语义版本的预发布顺序，特殊版本只认同值或纯数字段，不对任意文本猜测大小。
// 逻辑流：尝试语义版本 => 忽略前导 v 和大小写核对同值 => 按十进制位数及同位数字逐段比较。
func compareModVersions(left, right string) (int, bool) {
	left, right = strings.TrimSpace(left), strings.TrimSpace(right)
	a, errA := semver.NewVersion(left)
	b, errB := semver.NewVersion(right)
	if errA == nil && errB == nil {
		return a.Compare(b), true
	}
	left, right = strings.TrimLeft(left, "vV"), strings.TrimLeft(right, "vV")
	if strings.EqualFold(left, right) {
		return 0, true
	}
	x, y := numericModVersion(left), numericModVersion(right)
	if x == nil || y == nil {
		return 0, false
	}
	return slices.CompareFunc(x, y, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
	}), true
}

// match 职责：按名称、作者和最低版本判断候选能否满足依赖。使用：内置组件排除和本机检查共用。
// 边界：仅明确不同作者时排除同名项；有版本要求但实际版本缺失时保留待核实状态。
func (required ModRequirement) match(actual ModRequirement) string {
	if required.Name == "" || actual.Name == "" {
		return "missing"
	}
	if required.compound != "" && actual.Owner != "" {
		if !strings.EqualFold(required.compound, actual.Owner+"-"+actual.Name) {
			return "missing"
		}
	} else if !strings.EqualFold(required.Name, actual.Name) {
		return "missing"
	}
	if required.Owner != "" && actual.Owner == "" {
		return "unverified"
	}
	if required.compound == "" && required.Owner != "" && !strings.EqualFold(required.Owner, actual.Owner) {
		return "missing"
	}
	if required.Version != "" {
		if actual.Version == "" {
			return "unverified"
		}
		if order, ok := compareModVersions(actual.Version, required.Version); !ok || order < 0 {
			return "versionMismatch"
		}
	}
	return "installed"
}

// modDependencyManifest 职责：将每份清单与其所在目录配对。使用：包级清单选择和内置依赖核对。
// 边界：目录只用于识别作者，不合并到原始清单。
type modDependencyManifest struct {
	// fields 职责：保存原始清单。使用：读取声明字段。边界：保留原始内容供包级展示。
	fields map[string]interface{}
	// dirName 职责：保存清单的直接父目录名。使用：识别标准组件目录。边界：根清单留空。
	dirName string
}

// collectDependencies 职责：汇总整包所有清单的依赖，识别已内置的组件。使用：布局检查收齐全部清单后调用。
// 边界：无法比较的框架要求保留已有值；未满足的依赖保留给环境复核，最多返回 64 条。
// 逻辑流：收齐组件身份 => 选取最高可比较的框架要求 => 排除包内已满足的依赖。
func (result *ModPackageInspection) collectDependencies(manifests []modDependencyManifest) {
	provided := make(ModDependencyIndex)
	for _, manifest := range manifests {
		id := manifestRequirementWithDir(manifest.fields, manifest.dirName)
		provided.add(dependencyEvidence{id: id, enabled: true})
	}
	for _, manifest := range manifests {
		for _, raw := range dependencyStrings(manifest.fields["dependencies"]) {
			raw = strings.TrimSpace(raw)
			required := ParseModRequirement(raw)
			if strings.EqualFold(required.Name, "BepInEx") || strings.EqualFold(required.Name, "BepInExPack") {
				if result.BepInExRequired != "" {
					current := ParseModRequirement(result.BepInExRequired)
					if order, ok := compareModVersions(required.Version, current.Version); !ok || order <= 0 {
						continue
					}
				}
				result.BepInExRequired = raw
				continue
			}
			if raw == "" || len(result.Dependencies) >= 64 || contains(result.Dependencies, raw) {
				continue
			}
			bundled, _, _ := provided.Lookup(required)
			if bundled != "installed" {
				result.Dependencies = append(result.Dependencies, raw)
			}
		}
	}
}
