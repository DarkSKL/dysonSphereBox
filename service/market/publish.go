package market

// 文件职责：编排本机选择、资源库快选与发布。
// 使用：市场发布表单提供元信息和选中的本地路径。
// 边界：本地路径不混入 meta，临时压缩包在上传结束或失败后删除。

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	api "DysonSphereBox/apiDefinition/market"
	"DysonSphereBox/core"
	env "DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/forum"
	h "DysonSphereBox/helper/market"
	"DysonSphereBox/helper/system"
)

// SelectUploadFile 职责：选择市场资源；使用：发布和发版；边界：只允许五种资源。
func (s *MarketService) SelectUploadFile(kind string) (*env.LibraryCandidate, error) {
	if !h.ValidKind(kind) {
		return nil, h.Failure("invalid", "资源类型无效")
	}
	return s.selectFile(kind)
}

// PrepareDroppedUploadFile 职责：校验经由 Wails 桌面拖入的资源文件并登记上传白名单；使用：创作台资源文件拖放区；边界：仅接受五类资源的合法普通文件，目录请走本机库挑选。
// 逻辑流：1. 校验资源类型与绝对路径 => 2. Lstat 检查普通非空文件与允许后缀 => 3. 写入本会话已选白名单并返回候选元数据。
func (s *MarketService) PrepareDroppedUploadFile(kind, rawPath string) (*env.LibraryCandidate, error) {
	if !h.ValidKind(kind) {
		return nil, h.Failure("invalid", "资源类型无效")
	}
	path := strings.TrimSpace(rawPath)
	if path == "" || !filepath.IsAbs(path) {
		return nil, h.Failure("invalidFile", "未能解析本地文件路径，请点击区域从电脑选择")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, h.Failure("invalidFile", "无法读取拖入文件，请重新选择")
	}
	if info.IsDir() {
		return nil, h.Failure("invalidFile", "暂不支持直接拖入文件夹，请点击「从本机库挑选」上传")
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 {
		return nil, h.Failure("invalidFile", "请拖入非空的普通文件")
	}
	if !h.ValidExtension(kind, filepath.Ext(path)) {
		return nil, h.Failure("forbiddenFileType", fmt.Sprintf("当前资源类型仅支持 %s 文件", strings.Join(h.ExtensionsFor(kind), " / ")))
	}
	s.recordSelected(kind, path)
	return &env.LibraryCandidate{Path: path, Name: info.Name(), Size: info.Size()}, nil
}

// SelectCoverImage 职责：选择封面；使用：发布表单；边界：取消返回空值。
func (s *MarketService) SelectCoverImage() (*env.LibraryCandidate, error) {
	return s.selectFile("cover")
}

// StageCoverImage 职责：暂存前端 16:9 裁剪导出的 JPEG 封面并登记上传白名单；使用：创作台封面裁剪确认后调用；边界：超过容量上限时淘汰最早的自建临时目录，不触碰用户原文件。
// 逻辑流：1. 调用 helper.StageCoverJPEG 校验并落盘 => 2. 登记上传白名单与暂存目录表 => 3. 超容淘汰旧暂存目录并返回候选元数据。
func (s *MarketService) StageCoverImage(jpegBase64 string) (*env.LibraryCandidate, error) {
	const maxStagedCovers = 24
	candidate, tempDir, err := h.StageCoverJPEG(jpegBase64)
	if err != nil {
		return nil, err
	}
	var evictedDirs []string
	s.mu.Lock()
	if s.selected == nil || len(s.selected) >= 64 {
		s.selected = make(map[[2]string]struct{})
	}
	s.selected[[2]string{"cover", candidate.Path}] = struct{}{}
	if s.stagedCovers == nil {
		s.stagedCovers = make(map[string]string)
	}
	s.stagedCovers[candidate.Path] = tempDir
	s.stagedCoverOrder = append(s.stagedCoverOrder, candidate.Path)
	for len(s.stagedCoverOrder) > maxStagedCovers {
		oldest := s.stagedCoverOrder[0]
		s.stagedCoverOrder = s.stagedCoverOrder[1:]
		if dir, ok := s.stagedCovers[oldest]; ok {
			evictedDirs = append(evictedDirs, dir)
			delete(s.stagedCovers, oldest)
			delete(s.selected, [2]string{"cover", oldest})
		}
	}
	s.mu.Unlock()
	for _, dir := range evictedDirs {
		_ = os.RemoveAll(dir)
	}
	return candidate, nil
}

// ReleaseStagedCover 职责：清理不再使用的暂存裁剪封面临时目录；使用：更换/移除封面或关闭资源创作标签时调用；边界：仅删除本服务登记的暂存目录，忽略未知路径。
func (s *MarketService) ReleaseStagedCover(path string) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return
	}
	s.mu.Lock()
	dir, ok := s.stagedCovers[trimmed]
	if ok {
		delete(s.stagedCovers, trimmed)
		delete(s.selected, [2]string{"cover", trimmed})
		nextOrder := s.stagedCoverOrder[:0]
		for _, item := range s.stagedCoverOrder {
			if item != trimmed {
				nextOrder = append(nextOrder, item)
			}
		}
		s.stagedCoverOrder = nextOrder
	}
	s.mu.Unlock()
	if ok && dir != "" {
		_ = os.RemoveAll(dir)
	}
}

// recordSelected 职责：登记用户已确认的本机路径；使用：原生对话框与拖放文件通过校验后调用；边界：超容时重置表以控制内存占用。
func (s *MarketService) recordSelected(kind, path string) {
	s.mu.Lock()
	if len(s.selected) >= 64 || s.selected == nil {
		s.selected = make(map[[2]string]struct{})
	}
	s.selected[[2]string{kind, path}] = struct{}{}
	s.mu.Unlock()
}

// selectFile 职责：保存原生对话框确认的文件；使用：资源与封面选择；边界：不接受任意 WebView 路径。
func (s *MarketService) selectFile(kind string) (*env.LibraryCandidate, error) {
	if core.GLOBAL.RuntimeContext == nil {
		return nil, h.Failure("unavailable", "桌面尚未就绪")
	}
	dialog := system.FileDialog{Title: "选择资源市场文件", FileType: "支持的文件", Pattern: h.Pattern(kind)}
	path, err := dialog.Open(s.ctx())
	if err != nil || path == "" {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || !h.ValidExtension(kind, filepath.Ext(path)) {
		return nil, h.Failure("invalidFile", "请选择支持的普通文件")
	}
	s.recordSelected(kind, path)
	return &env.LibraryCandidate{Path: path, Name: info.Name(), Size: info.Size()}, nil
}

// ListLocalLibraryCandidates 职责：枚举可发布的库资源；使用：市场快选；边界：不自动上传。
func (s *MarketService) ListLocalLibraryCandidates(kind string) ([]env.LibraryCandidate, error) {
	return env.MarketCandidates(kind)
}

// selectedSource 职责：匹配用户选择、暂存封面或当前库内条目；使用：组装上传文件；边界：目录只允许从库内选择。
func (s *MarketService) selectedSource(kind, path string) (bool, error) {
	s.mu.Lock()
	_, selected := s.selected[[2]string{kind, path}]
	_, stagedCover := s.stagedCovers[path]
	s.mu.Unlock()
	if selected || (kind == "cover" && stagedCover) {
		return false, nil
	}
	if kind != "cover" {
		candidates, err := env.MarketCandidates(kind)
		if err != nil {
			return false, err
		}
		for _, item := range candidates {
			if item.Path == path {
				return item.Directory, nil
			}
		}
	}
	return false, h.Failure("invalidFile", "请重新选择本地文件")
}

// PublishInput 职责：收集工作台草稿和文件绑定；使用：带正文图片的发布和修订；边界：仅 Meta 会编码为远端 JSON。
type PublishInput struct {
	// Meta 职责：资源正文与属性；使用：上传表单；边界：不包含本地文件地址。
	Meta api.PublishMeta `json:"meta"`
	// FilePath 职责：本机资源来源；使用：本地选择或库快选；边界：编辑时可省略。
	FilePath string `json:"filePath"`
	// CoverPath 职责：本地封面；使用：发布与修订；边界：空串不上传新封面。
	CoverPath string `json:"coverPath"`
	// DescriptionImages 职责：待传正文插图；使用：按槽位生成附件；边界：服务端已有图片只保留数字占位。
	DescriptionImages []h.PublishImageInput `json:"descriptionImages"`
}

// PublishResource 职责：提交新资源和正文插图；使用：创作工作台；边界：新建不允许引用其他资源的媒体。
func (s *MarketService) PublishResource(key string, input PublishInput) (api.PublishResult, error) {
	return s.publish(key, 0, input, nil)
}

// UpdateResource 职责：复核作者和正文图片归属后修订；使用：工作台编辑；边界：保留原来源，不能复用其他资源的图片。
func (s *MarketService) UpdateResource(key string, id uint, input PublishInput) (api.PublishResult, error) {
	if key == "" {
		return api.PublishResult{}, h.Failure("unauthorized", "请先登录")
	}
	current, err := s.GetResourceDetail(key, id)
	if err != nil {
		return api.PublishResult{}, err
	}
	if !current.IsOwner {
		return api.PublishResult{}, h.Failure("forbidden", "仅作者可编辑")
	}
	input.Meta.ResourceType, input.Meta.Source = current.ResourceType, current.Source
	if (current.State == "visible" || current.VersionNumber > 1) && (strings.TrimSpace(input.FilePath) != "" || strings.TrimSpace(input.Meta.BlueprintCode) != "") {
		if err := validateRevisionContent(input, current); err != nil {
			return api.PublishResult{}, err
		}
	}
	return s.publish(key, id, input, current.DescriptionImages)
}

func validateRevisionContent(input PublishInput, current api.ResourceDetailDTO) error {
	candidate := h.NormalizeVersionLabel(input.Meta.VersionLabel)
	if candidate == "" {
		return h.Failure("invalid", "请填写新版本号")
	}
	if candidate == h.NormalizeVersionLabel(current.VersionLabel) {
		return h.Failure("duplicateVersion", "新版本号不能与当前或历史版本重复")
	}
	for _, version := range current.Versions {
		if candidate == h.NormalizeVersionLabel(version.VersionLabel) {
			return h.Failure("duplicateVersion", "新版本号不能与当前或历史版本重复")
		}
	}
	if h.LogicalTextLength(strings.TrimSpace(input.Meta.Changelog)) < 2 {
		return h.Failure("changelogRequired", "发布新版本请填写更新日志（至少 2 个字）")
	}
	if code := strings.TrimSpace(input.Meta.BlueprintCode); code != "" {
		normalized, err := h.InlineCode(input.Meta.ResourceType, code)
		if err != nil {
			return err
		}
		actual := sha256.Sum256([]byte(normalized))
		if strings.EqualFold(hex.EncodeToString(actual[:]), current.SHA256) {
			return h.Failure("duplicateFile", "所选文件内容与当前版本完全相同，无需发布新版本")
		}
		return nil
	}
	if strings.TrimSpace(input.FilePath) != "" {
		info, err := os.Stat(input.FilePath)
		if err == nil && info.Mode().IsRegular() {
			actual, err := h.FileSHA256(input.FilePath)
			if err == nil && strings.EqualFold(actual, current.SHA256) {
				return h.Failure("duplicateFile", "所选文件内容与当前版本完全相同，无需发布新版本")
			}
		}
	}
	return nil
}

// publish 职责：依照当前限额发送市场表单；使用：发布和修订；边界：编辑不发送创建专属字段。
// 逻辑流：检查草稿和会话 => 校验来源和体积 => 临时打包目录 => 流式上传并清理。
func (s *MarketService) publish(key string, id uint, input PublishInput, existing []api.MediaDTO) (api.PublishResult, error) {
	var result api.PublishResult
	meta, filePath, coverPath := input.Meta, input.FilePath, input.CoverPath
	if key == "" {
		return result, h.Failure("unauthorized", "请先登录")
	}
	if err := h.ValidateMeta(&meta, id != 0, filePath != "", coverPath != ""); err != nil {
		return result, err
	}
	if err := h.ValidateDescription(meta, input.DescriptionImages, existing); err != nil {
		return result, err
	}
	limits, err := s.Limits(key)
	if err != nil {
		return result, err
	}
	if int64(len(meta.BlueprintCode)) > limits.MaxBytes[meta.ResourceType] {
		return result, h.Failure("fileTooLarge", "资源编码超过该类型的容量上限")
	}
	var files []forum.MultipartFilePart
	for _, part := range []struct{ field, kind, path string }{{"file", meta.ResourceType, filePath}, {"cover", "cover", coverPath}} {
		if part.path == "" {
			continue
		}
		dir, err := s.selectedSource(part.kind, part.path)
		if err != nil {
			return result, err
		}
		if dir {
			temp, err := forum.CreateDownloadTempDir("market-upload")
			if err != nil {
				return result, err
			}
			defer os.RemoveAll(temp)
			part.path, err = h.ZipCandidate(part.kind, part.path, temp)
			if err != nil {
				return result, err
			}
		}
		file, err := h.Inspect(part.kind, part.path, limits)
		if err != nil {
			return result, err
		}
		files = append(files, forum.MultipartFilePart{FieldName: part.field, File: file})
	}
	images, err := h.DescriptionParts(input.DescriptionImages)
	if err != nil {
		return result, err
	}
	result, err = h.Upload(s.ctx(), key, id, meta, append(files, images...))
	if err == nil {
		h.Record("publish", result.ID)
	}
	return result, err
}
