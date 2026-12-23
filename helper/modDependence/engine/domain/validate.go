package domain

// 文件职责：提供组件身份、输入和取消检查。
// 使用：安装入口和依赖解析共享这些纯校验。
// 边界：只验证输入文本，文件类型、目录边界和归档内容由准备层确认。

import (
	"context"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	api "DysonSphereBox/apiDefinition/modDependence"
	"DysonSphereBox/constant/modDependence/artifact"
	"DysonSphereBox/constant/modDependence/bepinex"
	"DysonSphereBox/constant/modDependence/source"
	"DysonSphereBox/helper/modDependence/fileops"
)

// IsBepInEx 职责：识别 DSP 框架及两组历史 Thunderstore 别名。使用：市场、解析器和本地安装共享。边界：判断独立框架属性，保留原依赖版本供调用方查看。
func IsBepInEx(owner, name string) bool {
	if strings.EqualFold(owner, bepinex.Owner) && strings.EqualFold(name, bepinex.Name) {
		return true
	}
	return strings.EqualFold(name, "BepInExPack") && (strings.EqualFold(owner, "BepInEx") || strings.EqualFold(owner, "bbepis"))
}

// 职责：限制 key 片段的路径和控制字符。使用：身份解析与输入验证。边界：保留普通版本文本和 Unicode 名称。
func keyPart(part string) bool {
	return part != "" && part != "." && part != ".." && utf8.ValidString(part) &&
		!strings.ContainsAny(part, "<>:\"/\\|?*") && strings.IndexFunc(part, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}) < 0
}

// Validate 职责：检查来源、版本身份和产物路径。使用：安装入口及市场返回校验。边界：保留 Thunderstore 本地产物和空下载地址的缓存恢复入口。
func Validate(pack api.RemoteModPackageDTO) error {
	if pack.Key != strings.TrimSpace(pack.Key) {
		return fmt.Errorf("包 key 包含首尾空白")
	}
	switch pack.Source {
	case source.ModSourceThunderstore:
		key, valid := ParseThunderstoreKey(pack.Key)
		if !valid {
			return fmt.Errorf("无效的 Thunderstore 包 key：%q", pack.Key)
		}
		if (pack.Namespace != "" && !strings.EqualFold(pack.Namespace, key.Namespace)) ||
			(pack.Name != "" && !strings.EqualFold(pack.Name, key.Name)) ||
			(pack.Version != "" && pack.Version != key.Version) {
			return fmt.Errorf("Thunderstore 包元数据与 key 不一致：%q", pack.Key)
		}
	case source.ModSourceManual:
		id, ok := strings.CutPrefix(pack.Key, "manual:")
		if !ok || strings.TrimSpace(id) == "" || strings.IndexFunc(id, unicode.IsControl) >= 0 {
			return fmt.Errorf("无效的手动包 key：%q", pack.Key)
		}
	default:
		return fmt.Errorf("不支持的 Mod 来源：%q", pack.Source)
	}

	switch pack.ArtifactKind {
	case artifact.ArtifactKindLocalDir, artifact.ArtifactKindLocalZip:
		return validateLocalPath(pack.LocalPath)
	case artifact.ArtifactKindRemoteZip, "":
		if pack.DownloadURL == "" {
			return nil
		}
		parsed, err := url.Parse(strings.TrimSpace(pack.DownloadURL))
		if err != nil || parsed.Hostname() == "" || parsed.User != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") {
			return fmt.Errorf("下载地址必须是无账号信息的绝对 HTTP(S) URL")
		}
		return nil
	default:
		return fmt.Errorf("不支持的 Mod 产物类型：%q", pack.ArtifactKind)
	}
}

// 职责：拒绝本地路径穿越、设备路径和数据流语法。使用：验证本地 ZIP 或目录。边界：实际链接和文件类型由准备层校验。
func validateLocalPath(path string) error {
	if strings.TrimSpace(path) == "" || !utf8.ValidString(path) || strings.IndexFunc(path, unicode.IsControl) >= 0 {
		return fmt.Errorf("无效的本地产物路径")
	}
	slash := strings.ReplaceAll(path, `\`, "/")
	for _, part := range strings.Split(slash, "/") {
		if strings.TrimRight(part, " ") == ".." {
			return fmt.Errorf("本地产物路径含上级目录")
		}
	}
	if strings.HasPrefix(slash, "//?/") || strings.HasPrefix(slash, "//./") ||
		strings.Contains(slash[len(filepath.VolumeName(path)):], ":") {
		return fmt.Errorf("不支持设备路径或数据流路径")
	}
	return nil
}

// Check 职责：将已结束的上下文映射为安装取消。使用：准备和解析的工作边界。边界：不修改上下文。
func Check(ctx context.Context) error {
	if ctx != nil && ctx.Err() != nil {
		return fileops.ErrInstallCancelled
	}
	return nil
}
