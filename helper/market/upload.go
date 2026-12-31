package market

// 文件职责：校验上传草稿、封面和本地资源文件。
// 使用：桌面选择器和发布服务复核后流式发送。
// 边界：仅采用市场白名单与服务器限额交集，最终审核由服务器完成。

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	api "DysonSphereBox/apiDefinition/market"
	"DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/forum"
	"DysonSphereBox/helper/sphereblueprint"
)

// extensions 职责：固定本机安全后缀；使用：选择和下载；边界：不随远端放宽。
var extensions = map[string][]string{
	"mod": {".zip"}, "blueprint": {".txt", ".zip"}, "save": {".dsv"},
	"mecha": {".mecha"}, "shell": {".txt"},
	"cover": {".jpg", ".jpeg", ".png", ".webp"},
}

// ValidKind 职责：校验发布类型；使用：查询和上传；边界：封面不独立发布。
func ValidKind(kind string) bool { return kind != "cover" && len(extensions[kind]) > 0 }

// Pattern 职责：构造本地对话框过滤项；使用：选择文件；边界：不代替发送前检查。
func Pattern(kind string) string { return "*" + strings.Join(extensions[kind], ";*") }

// ValidExtension 职责：校验本地扩展名；使用：上传及下载；边界：不允许未知可执行后缀。
func ValidExtension(kind, ext string) bool {
	return slices.Contains(extensions[kind], strings.ToLower(ext))
}

// ExtensionsFor 职责：返回指定资源类型允许的本机后缀副本；使用：拖放提示和校验文案；边界：未知类型返回空切片，不暴露内部切片引用。
func ExtensionsFor(kind string) []string {
	return slices.Clone(extensions[kind])
}

// StageCoverJPEG 职责：校验前端裁剪导出的 16:9 JPEG 封面并写入便携版临时目录；使用：MarketService.StageCoverImage 调用；边界：仅接受合法 JPEG、尺寸在 64~4096px 且体积不超过当前市场上限，失败时自动清理临时目录。
// 逻辑流：1. 清洗并限量校验 Base64 长度 => 2. 解码并验证 JPEG 魔数与像素尺寸 => 3. 创建便携版临时目录并写入 cover.jpg => 4. 返回候选文件元数据与临时目录路径。
func StageCoverJPEG(jpegBase64 string, limits api.LimitsDTO) (*environment.LibraryCandidate, string, error) {
	maxCoverBytes := FileLimitBytes("cover", ".jpg", limits)
	trimmed := strings.TrimSpace(jpegBase64)
	if idx := strings.Index(trimmed, ","); idx >= 0 && strings.HasPrefix(strings.ToLower(trimmed[:idx]), "data:image/jpeg;base64") {
		trimmed = strings.TrimSpace(trimmed[idx+1:])
	}
	if trimmed == "" {
		return nil, "", Failure("invalidFile", "封面内容为空，请重新选择图片")
	}
	if int64(len(trimmed)) > maxCoverBytes && len(trimmed) > base64.StdEncoding.EncodedLen(int(maxCoverBytes))+64 {
		return nil, "", Failure("fileTooLarge", "封面图片超过 "+forum.FormatByteLimit(maxCoverBytes)+" 上限")
	}
	raw, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil || len(raw) == 0 {
		return nil, "", Failure("invalidFile", "封面图片编码无效，请重新裁剪")
	}
	if int64(len(raw)) > maxCoverBytes {
		return nil, "", Failure("fileTooLarge", "封面图片超过 "+forum.FormatByteLimit(maxCoverBytes)+" 上限")
	}
	if http.DetectContentType(raw) != "image/jpeg" {
		return nil, "", Failure("invalidFile", "封面格式无效，请使用 JPEG 图片")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || format != "jpeg" || cfg.Width < 64 || cfg.Height < 64 || cfg.Width > 4096 || cfg.Height > 4096 {
		return nil, "", Failure("invalidFile", "封面尺寸需在 64~4096 像素之间")
	}
	tempDir, err := forum.CreateDownloadTempDir("market-cover")
	if err != nil {
		return nil, "", Failure("requestFailed", "无法创建封面暂存目录")
	}
	target := filepath.Join(tempDir, "cover.jpg")
	if err := os.WriteFile(target, raw, 0600); err != nil {
		_ = os.RemoveAll(tempDir)
		return nil, "", Failure("requestFailed", "暂存封面文件失败")
	}
	return &environment.LibraryCandidate{Path: target, Name: "cover.jpg", Size: int64(len(raw))}, tempDir, nil
}

// modKey 职责：限定稳定模组键；使用：点赞和分类；边界：不含版本号。
var modKey = regexp.MustCompile(`^thunderstore:[a-z0-9._-]{1,120}:[a-z0-9._-]{1,120}$`)

// ValidModKey 职责：验证跨版本标识；使用：模组写接口；边界：拒绝未规范化的键。
func ValidModKey(key string) bool { return modKey.MatchString(key) }

// ValidCategories 职责：验证分类数量和去重；使用：发布和投票；边界：空数组可撤票。
func ValidCategories(ids []uint) bool {
	return len(ids) <= 2 && !slices.Contains(ids, 0) && (len(ids) != 2 || ids[0] != ids[1])
}

// uuid 职责：校验发布幂等键；使用：新建和更新；边界：不改变重试键。
var uuid = regexp.MustCompile(`(?i)^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)

// InlineCode 职责：按资源类型解析编码；使用：发布和入库；边界：只有可解析的对应类型编码可作内联资源。
func InlineCode(kind, code string) (string, error) {
	switch kind {
	case "shell":
		value, err := environment.NormalizeShellCode(code)
		if err != nil {
			return "", Failure("invalidFile", err.Error())
		}
		return value, nil
	case "blueprint":
		kind, err := environment.ValidateBlueprintText(code)
		if err != nil {
			return "", Failure("invalidFile", err.Error())
		}
		if kind != "factory" {
			return "", Failure("invalidFile", "请填写以 BLUEPRINT: 开头的单蓝图编码")
		}
		return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(code), "\uFEFF")), nil
	default:
		return "", Failure("invalid", "只有蓝图与球壳支持内联编码")
	}
}

// defaultFileLimits 职责：提供市场文件上限的兼容默认值；使用：服务端缺项或返回非正数时回退；边界：球壳上限同时受本机解析能力限制。
var defaultFileLimits = map[string]int64{
	"blueprintSingle": 4 << 20, "blueprint": 128 << 20, "mod": 512 << 20, "save": 1024 << 20,
	"mecha": 64 << 20, "shell": sphereblueprint.MaxTextBytes, "cover": 5 << 20, "image": 20 << 20, "reviewImage": 10 << 20,
}

// FileLimitBytes 职责：按市场类型和后缀解析单文件上限；使用：选图、封面、上传和编码预检；边界：球壳取本机和有效服务端限额的较小值。
func FileLimitBytes(kind, ext string, limits api.LimitsDTO) int64 {
	if kind == "blueprint" && strings.ToLower(ext) == ".txt" {
		kind = "blueprintSingle"
	}
	if value := limits.MaxBytes[kind]; value > 0 {
		if kind == "shell" {
			return min(value, sphereblueprint.MaxTextBytes)
		}
		return value
	}
	return defaultFileLimits[kind]
}

// ValidateMeta 职责：按服务端市场协议逐项校验发版与修订草稿元信息；使用：MarketService 上传前预检；边界：编辑允许仅更新元信息，并针对每个字段返回精确错误说明，避免透传笼统参数错误。
// 逻辑流：1. 清洗首尾空白并核对请求标识/资源类型/标题 => 2. 校验简介、更新日志与正文长度 => 3. 按资源类型核对模组分类与自定义标签 => 4. 校验版本号、封面冲突与文件/内联来源规则。
func ValidateMeta(m *api.PublishMeta, update, hasFile, hasCover bool, limits api.LimitsDTO) error {
	m.Title = strings.TrimSpace(m.Title)
	m.VersionLabel = strings.TrimSpace(m.VersionLabel)
	if !uuid.MatchString(m.RequestID) {
		return Failure("invalid", "提交请求标识无效，请重试")
	}
	if !ValidKind(m.ResourceType) {
		return Failure("invalid", "资源类型无效")
	}
	if utf8.RuneCountInString(m.Title) > 80 {
		return Failure("invalid", "请填写资源标题（1 至 80 字）")
	}
	if !ValidLightText(m.Summary, 200, 400, limits.MaxSummaryEmojis) {
		return Failure("invalid", fmt.Sprintf("卡片简介最多 200 字、%d 个表情，且不可包含正文图片占位", limits.MaxSummaryEmojis))
	}
	if !ValidLightText(m.Changelog, 1000, 1500, limits.MaxChangelogEmojis) {
		return Failure("invalid", fmt.Sprintf("更新日志最多 1000 字、%d 个表情，且不可包含正文图片占位", limits.MaxChangelogEmojis))
	}
	if utf8.RuneCountInString(m.Description) > limits.MaxDescriptionChars {
		return Failure("invalid", fmt.Sprintf("资源说明不能超过 %d 字", limits.MaxDescriptionChars))
	}
	if m.Tags == nil {
		m.Tags = []string{}
	}
	if m.ModCategoryIDs == nil {
		m.ModCategoryIDs = []uint{}
	}
	if m.ResourceType == "mod" {
		m.CategoryID = 0
		if len(m.ModCategoryIDs) == 0 {
			return Failure("categoryRequired", "发布模组请至少选择 1 个模组分类（最多 2 个）")
		}
		if !ValidCategories(m.ModCategoryIDs) {
			return Failure("invalid", "模组分类最多选择 2 个且不可重复")
		}
	} else if len(m.ModCategoryIDs) > 0 {
		return Failure("invalid", "仅模组类型支持设置模组分类")
	}
	if len(m.Tags) > 5 {
		return Failure("invalid", "自定义标签最多添加 5 个")
	}
	for _, v := range m.Tags {
		if strings.TrimSpace(v) == "" {
			return Failure("invalid", "自定义标签不能为空")
		}
		if utf8.RuneCountInString(v) > 24 {
			return Failure("invalid", "单个自定义标签不能超过 24 字")
		}
	}
	if utf8.RuneCountInString(m.GameVersion) > 40 {
		return Failure("invalid", "游戏版本号不能超过 40 字")
	}
	if utf8.RuneCountInString(m.VersionLabel) > 32 {
		return Failure("invalid", "版本号不能超过 32 字")
	}
	// 市场与论坛共用官方清单，预设仅存在于 meta，独立封面仍按文件路径复核。
	if m.CoverPreset != "" {
		if hasCover {
			return Failure("invalid", "上传封面和官方预选封面只能选择一种")
		}
		if err := forum.ValidatePostCover("", "", m.CoverPreset); err != nil {
			return Failure("invalid", "请选择有效的官方预选封面")
		}
	}
	if m.RemoveCover && (!update || hasCover) {
		return Failure("invalid", "不能同时移除和上传封面")
	}
	if !update && m.VersionLabel == "" {
		return Failure("invalid", "请填写初始版本号（如 1.0.0）")
	}
	if update && (hasFile || m.BlueprintCode != "") && m.VersionLabel == "" {
		return Failure("invalid", "上传资源文件或编码请填写版本号")
	}
	switch m.Source {
	case "inline":
		if hasFile || (m.ResourceType != "blueprint" && m.ResourceType != "shell") {
			return Failure("invalid", "只有单份蓝图或球壳可使用内联编码，不能同时上传文件")
		}
		if !update || m.BlueprintCode != "" {
			code, err := InlineCode(m.ResourceType, m.BlueprintCode)
			if err != nil {
				return err
			}
			if m.ResourceType == "shell" {
				limit := FileLimitBytes("shell", ".txt", limits)
				if int64(len(code)) > limit {
					return Failure("fileTooLarge", fmt.Sprintf("球壳编码超过允许上限（%s）", formatLimitBytes(limit)))
				}
			}
			m.BlueprintCode = code
		}
	case "upload":
		if (!update && !hasFile) || m.BlueprintCode != "" {
			return Failure("invalid", "请选择待上传文件")
		}
	default:
		return Failure("invalid", "资源来源无效")
	}
	return nil
}

// inspectBlueprintUpload 职责：核对市场单份蓝图的正文和原文摘要；使用：上传与入库预检。
// 边界：保留 UTF-8 说明的兼容性，单独的 DYBP 编码必须使用球壳分类。
func inspectBlueprintUpload(path string) (kind, digest string, err error) {
	kind, digest, err = environment.ValidateBlueprintFile(path)
	if err != nil {
		return "", "", Failure("invalidFile", err.Error())
	}
	if kind == "sphere" {
		return "", "", Failure("invalidFile", "DYBP: 编码请使用球壳分类")
	}
	return kind, digest, nil
}

// ValidateBlueprintUploadSource 职责：复用蓝图和球壳的正文检查；使用：选择或拖入文件后及发送上传前。
// 边界：其它市场类型沿用原有检查，服务器限额和后缀仍由调用方核对。
func ValidateBlueprintUploadSource(kind, path string) error {
	switch {
	case kind == "shell":
		if _, err := environment.ReadShellFile(path); err != nil {
			return Failure("invalidFile", err.Error())
		}
	case kind == "blueprint" && strings.EqualFold(filepath.Ext(path), ".zip"):
		if err := environment.ValidateBlueprintPack(path); err != nil {
			return Failure("invalidFile", err.Error())
		}
	case kind == "blueprint":
		_, _, err := inspectBlueprintUpload(path)
		return err
	}
	return nil
}

// Inspect 职责：复核资源的大小、后缀和正文；使用：上传资源和封面；边界：服务端仍按市场配置检查限额及资源格式。
func Inspect(kind, path string, limits api.LimitsDTO) (forum.InspectedFile, error) {
	var f forum.InspectedFile
	info, err := os.Lstat(path)
	ext := strings.ToLower(filepath.Ext(path))
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return f, Failure("invalidFile", "文件为空、已移动或不可读取")
	}
	if !ValidExtension(kind, ext) || !slices.Contains(limits.Extensions[kind], ext) {
		return f, Failure("forbiddenFileType", "此资源类型不允许该后缀")
	}
	if maxSize := FileLimitBytes(kind, ext, limits); maxSize > 0 && info.Size() > maxSize {
		return f, Failure("fileTooLarge", fmt.Sprintf("文件超过允许上限（%s）", formatLimitBytes(maxSize)))
	}
	if kind == "mod" {
		if _, inspectErr := environment.InspectModSource(path); inspectErr != nil {
			return f, Failure("invalidFile", inspectErr.Error())
		}
	}
	if err := ValidateBlueprintUploadSource(kind, path); err != nil {
		return f, err
	}
	if kind == "cover" {
		file, err := os.Open(path)
		if err != nil {
			return f, Failure("invalidFile", "无法读取文件")
		}
		defer file.Close()
		raw, err := io.ReadAll(io.LimitReader(file, info.Size()+1))
		if err != nil || int64(len(raw)) != info.Size() {
			return f, Failure("invalidFile", "文件已变更，请重新选择")
		}
		if !slices.Contains([]string{"image/webp", "image/jpeg", "image/png"}, http.DetectContentType(raw)) {
			return f, Failure("invalidFile", "封面格式无效")
		}
	}
	return forum.InspectedFile{Name: info.Name(), Path: path, Size: info.Size(), Ext: ext}, nil
}

// formatLimitBytes 职责：将文件字节上限格式化为易读单位文本；使用：Inspect 体积超限提示；边界：仅用于面向用户的校验提示。
func formatLimitBytes(bytes int64) string {
	switch {
	case bytes >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(bytes)/float64(1<<20))
	case bytes >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(bytes)/float64(1<<10))
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}

// ZipCandidate 职责：临时打包已选库目录；使用：模组和蓝图合集上架；边界：拒绝链接、越界、脚本及超限条目，不打包库外文件。
// 逻辑流：锁定选中目录 => 逐文件限量写入 => 关闭 ZIP 后交给调用方上传并清理。
func ZipCandidate(kind, path, temp string) (string, error) {
	if kind != "mod" && kind != "blueprint" {
		return "", Failure("invalid", "仅模组和蓝图支持目录打包")
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return "", err
	}
	defer root.Close()
	target := filepath.Join(temp, filepath.Base(path)+".zip")
	file, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	defer file.Close()
	writer := zip.NewWriter(file)
	limit, entries := int64(512<<20), 2000
	if kind == "blueprint" {
		limit, entries = 128<<20, 500
	}
	count := 0
	err = filepath.WalkDir(path, func(name string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(path, name)
		if err != nil || !entry.Type().IsRegular() || !filepath.IsLocal(relative) {
			return Failure("invalidFile", "目录含链接或特殊文件")
		}
		ext := strings.ToLower(filepath.Ext(relative))
		if (kind == "blueprint" && ext != ".txt") || slices.Contains([]string{".exe", ".bat", ".cmd", ".ps1", ".msi", ".vbs", ".scr", ".sh"}, ext) {
			return Failure("forbiddenFileType", "目录中包含不允许的文件")
		}
		count++
		if count > entries {
			return Failure("invalidFile", "目录条目数超限")
		}
		source, err := root.Open(relative)
		if err != nil {
			return err
		}
		defer source.Close()
		out, err := writer.Create(filepath.ToSlash(relative))
		if err != nil {
			return err
		}
		maxSize := limit
		if kind == "blueprint" {
			maxSize = min(maxSize, 2<<20)
		}
		n, err := io.Copy(out, io.LimitReader(source, maxSize+1))
		if n > maxSize {
			return Failure("fileTooLarge", "目录或文件超过解压体积上限")
		}
		limit -= n
		return err
	})
	if err != nil {
		return "", err
	}
	if count == 0 {
		return "", Failure("invalidFile", "目录为空")
	}
	if err := writer.Close(); err != nil {
		return "", err
	}
	return target, nil
}
