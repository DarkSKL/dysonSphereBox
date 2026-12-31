package domain

// 文件职责：统一 Thunderstore 完整键的拆分、身份匹配和版本下限比较。
// 使用：安装解析、登记迁移、更新及诊断。
// 边界：保留兼容的作者-模组名索引，归属比较使用拆开的字段。

import (
	"strings"

	"DysonSphereBox/constant/modDependence/source"
	"github.com/Masterminds/semver/v3"
)

// ThunderstoreKey 职责：保留合法完整键的各独立字段；使用：身份索引和版本校验；边界：原始版本文本不规范化。
type ThunderstoreKey struct {
	// Namespace 保存原始作者命名空间。
	Namespace string
	// Name 保存原始包名。
	Name string
	// Version 保存原始版本段。
	Version string
}

// ParseThunderstoreKey 职责：验证并拆分完整键；使用：所有按来源身份查找的引擎入口；边界：外层输入校验仍可拒绝首尾空格。
func ParseThunderstoreKey(key string) (ThunderstoreKey, bool) {
	origin, tail, ok := strings.Cut(strings.TrimSpace(key), ":")
	if !ok || origin != string(source.ModSourceThunderstore) {
		return ThunderstoreKey{}, false
	}
	namespace, tail, ok := strings.Cut(tail, ":")
	if !ok {
		return ThunderstoreKey{}, false
	}
	name, version, ok := strings.Cut(tail, ":")
	if !ok || !keyPart(namespace) || !keyPart(name) || !keyPart(version) {
		return ThunderstoreKey{}, false
	}
	return ThunderstoreKey{Namespace: namespace, Name: name, Version: version}, true
}

// Identity 职责：提供兼容旧调用方的作者-包名索引；使用：目录名或既有复用快照；边界：归属匹配需使用独立字段。
func Identity(key string) string {
	parsed, ok := ParseThunderstoreKey(key)
	if !ok {
		return ""
	}
	return strings.ToLower(parsed.Namespace + "-" + parsed.Name)
}

// Identity 职责：生成保留作者和包名分界的索引；使用：版本分组和引用闭包；边界：无法解析的零值产生空键。
func (key ThunderstoreKey) Identity() string {
	if key.Namespace == "" || key.Name == "" {
		return ""
	}
	return strings.ToLower(key.Namespace + ":" + key.Name)
}

// SamePackage 职责：逐段比较 Thunderstore 命名空间和包名；使用：跨版本授权核验；边界：手动或无效键不会命中。
func SamePackage(a, b string) bool {
	_, _, ok := matchedVersions(a, b)
	return ok
}

// SameThunderstoreVersion 职责：比较同一模组的原始版本段；使用：精确锁版及同版复核；边界：构建元数据和版本前缀保留差异。
func SameThunderstoreVersion(a, b string) bool {
	left, right, ok := matchedVersions(a, b)
	return ok && left == right
}

// SatisfiesThunderstoreMinimum 职责：核对同一模组的最低版本；使用：普通依赖解析和历史迁移；边界：不可解析的版本仅接受文本完全一致。
func SatisfiesThunderstoreMinimum(actual, required string) bool {
	left, right, ok := matchedVersions(actual, required)
	if !ok || left == right {
		return ok
	}
	got, gotErr := semver.NewVersion(left)
	minimum, minErr := semver.NewVersion(right)
	return gotErr == nil && minErr == nil && got.Compare(minimum) >= 0
}

// matchedVersions 职责：先逐段核对身份再取版本；使用：同包、锁版和最低要求；边界：非法键不输出任何版本。
func matchedVersions(a, b string) (string, string, bool) {
	left, leftOK := ParseThunderstoreKey(a)
	right, rightOK := ParseThunderstoreKey(b)
	if !leftOK || !rightOK || !strings.EqualFold(left.Namespace, right.Namespace) || !strings.EqualFold(left.Name, right.Name) {
		return "", "", false
	}
	return left.Version, right.Version, true
}
