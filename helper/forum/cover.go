package forum

// 文件职责：处理论坛独立封面、官方预选封面与生成工程图所需的本地蓝图。
// 使用：由发布、编辑及草稿服务共用，官方封面只传标识。
// 边界：不上传文件，不修改蓝图库或用户原文件。

import (
	"bytes"
	"context"
	"encoding/base64"
	"image/jpeg"
	"path/filepath"
	"strings"
	"unicode/utf8"

	api "DysonSphereBox/apiDefinition/forum"
	"DysonSphereBox/core/request"
	environmentHelper "DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/modDependence/fileops"
)

// CoverPart 校验桌面裁剪结果并构造独立封面字段。
// 职责：按当前生效封面体积上限限制体积、格式及尺寸；使用：草稿保存及发帖前调用；边界：不占用正文图片槽位。
func CoverPart(encoded string) (MultipartFilePart, error) {
	return CoverPartWithLimit(encoded, ActiveLimits("").Files.MaxCoverBytes)
}

// CoverPartWithLimit 按指定最大字节数校验桌面裁剪结果并构造独立封面字段。
func CoverPartWithLimit(encoded string, maxBytes int64) (MultipartFilePart, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultLimits().Files.MaxCoverBytes
	}
	limit := int(maxBytes)
	limitText := FormatByteLimit(maxBytes)
	if len(encoded) > base64.StdEncoding.EncodedLen(limit) {
		return MultipartFilePart{}, InvalidInput("封面不能超过 " + limitText)
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) > limit {
		return MultipartFilePart{}, InvalidInput("封面数据无效或超过 " + limitText)
	}
	config, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width != 960 || config.Height != 540 {
		return MultipartFilePart{}, InvalidInput("封面必须为 960 × 540 的 JPEG 图片")
	}
	if _, err := jpeg.Decode(bytes.NewReader(data)); err != nil {
		return MultipartFilePart{}, InvalidInput("封面图片已损坏")
	}
	return MultipartFilePart{FieldName: "cover", Data: data, File: InspectedFile{Name: "cover.jpg", ContentType: "image/jpeg"}}, nil
}

// QueryCoverPresets 职责：查询登录会话下的官方预设；使用：编辑器预加载；边界：旧服 404 静默返回空列表，其余错误保留。
func QueryCoverPresets(ctx context.Context, input api.SessionRequest) (api.CoverPresetsResult, error) {
	result, err := DoJSON[api.CoverPresetsResult](ctx, api.CoverPresetsAPI, request.Input{
		SessionKey: input.SessionKey, Force: input.Force, SnapshotOnly: input.SnapshotOnly,
	})
	return normalizeCoverPresets(result, err)
}

// normalizeCoverPresets 职责：兼容缺省目录；使用：预选封面查询；边界：不吞掉鉴权失败等错误。
func normalizeCoverPresets(result api.CoverPresetsResult, err error) (api.CoverPresetsResult, error) {
	if domain, ok := err.(*requestError); ok && (domain.Reason == "unsupported" || domain.Reason == "notFound") {
		return api.CoverPresetsResult{List: []api.CoverPresetItem{}}, nil
	}
	if result.List == nil {
		result.List = []api.CoverPresetItem{}
	}
	return result, err
}

// ValidatePostCover 职责：校验官方预设白名单及文件互斥；使用：新帖和草稿传空动作，改帖传明确动作；边界：保留和移除均不传封面内容。
func ValidatePostCover(action, jpeg, preset string) error {
	if preset != "" {
		switch preset {
		case "blueprint-shell", "blueprint-matrix", "blueprint-grid",
			"video-orbit-frame", "video-film-arc", "video-viewfinder",
			"mod-slot", "mod-gear-core", "mod-crystal-array",
			"save-star-map", "save-logistics", "save-cluster-anchor",
			"general-dyson-ring", "general-astrolabe", "general-beacon":
		default:
			return InvalidInput("请选择有效的官方封面")
		}
	}
	hasFile := jpeg != ""
	if hasFile && preset != "" {
		return InvalidInput("上传封面和官方预选封面只能选择一种")
	}
	switch action {
	case "":
	case "keep", "remove":
		if hasFile || preset != "" {
			return InvalidInput("保留或移除封面时不能提交新封面")
		}
	case "replace":
		if !hasFile && preset == "" {
			return InvalidInput("更换封面时请选择图片或官方封面")
		}
	default:
		return InvalidInput("无效的封面更新方式")
	}
	return nil
}

// LocalBlueprintText 职责：仅返回可用于工程图的工厂蓝图；使用：解析已选 .txt 或蓝图库相对路径；边界：复用普通文件、大小和读前读后一致性检查，禁止返回普通文本。
func LocalBlueprintText(path string) (string, error) {
	path = resolveLocalFilePath("blueprint", path)
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".txt") || !allowBlueprintCoverPath(path) {
		return "", InvalidInput("请选择本地蓝图文本文件")
	}
	text, err := environmentHelper.ReadBlueprintTextFile(path)
	if err != nil {
		return "", InvalidInput("无法读取蓝图预览")
	}
	text = strings.TrimSpace(strings.TrimPrefix(text, "\ufeff"))
	if !strings.HasPrefix(text, "BLUEPRINT:") || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return "", InvalidInput("无法识别工厂蓝图")
	}
	return text, nil
}

// allowBlueprintCoverPath 职责：限定蓝图取码范围；使用：选取文件及恢复草稿后核对预览登记，蓝图库文件另行验证真实路径；边界：不接受未登记的库外路径或目录链接越界。
func allowBlueprintCoverPath(path string) bool {
	localPreviewRegistry.mu.RLock()
	for _, entry := range localPreviewRegistry.entries {
		if entry.path == path && strings.HasPrefix(entry.contentType, "text/plain") {
			localPreviewRegistry.mu.RUnlock()
			return true
		}
	}
	localPreviewRegistry.mu.RUnlock()
	root, err := (environmentHelper.Resolver{}).LibraryRoot("blueprints")
	if err != nil || !fileops.IsSubPath(root, path) {
		return false
	}
	actualRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	actualPath, err := filepath.EvalSymlinks(path)
	return err == nil && fileops.IsSubPath(actualRoot, actualPath)
}
