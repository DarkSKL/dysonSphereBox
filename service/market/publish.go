package market

// 文件职责：编排本机选择、资源库快选与发布。
// 使用：市场发布表单提供元信息和选中的本地路径。
// 边界：本地路径不混入 meta，临时压缩包在上传结束或失败后删除。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	forumAPI "DysonSphereBox/apiDefinition/forum"
	api "DysonSphereBox/apiDefinition/market"
	"DysonSphereBox/core"
	env "DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/forum"
	h "DysonSphereBox/helper/market"
	"DysonSphereBox/helper/system"
	"DysonSphereBox/helper/system/account"
)

// SelectUploadFile 职责：选择市场资源；使用：发布和发版；边界：只允许五种资源。
func (s *MarketService) SelectUploadFile(kind string) (*env.LibraryCandidate, error) {
	if !h.ValidKind(kind) {
		return nil, h.Failure("invalid", "资源类型无效")
	}
	return s.selectFile(kind)
}

// PrepareDroppedUploadFile 职责：校验经由 Wails 桌面拖入的资源文件并登记上传白名单；使用：创作台资源文件拖放区；边界：仅接受五类资源的合法普通文件，目录请走本机库挑选。
// 逻辑流：1. 校验资源类型与绝对路径 => 2. 检查文件类型和蓝图或球壳正文 => 3. 登记已选文件并返回候选元数据。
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
	if err := h.ValidateBlueprintUploadSource(kind, path); err != nil {
		return nil, err
	}
	s.recordSelected(kind, path)
	return &env.LibraryCandidate{Path: path, Name: info.Name(), Size: info.Size()}, nil
}

// submissionLimits 职责：获取当前市场提交限额；使用：选图、发布、评价和作者回复共用；边界：复用会话级请求缓存，读取失败直接返回，只有缺项才用默认值。
func (s *MarketService) submissionLimits(key string) (api.LimitsDTO, error) {
	if key == "" {
		return api.LimitsDTO{}, h.Failure("unauthorized", "请先登录账号")
	}
	limits, err := s.Limits(key)
	if err != nil {
		return api.LimitsDTO{}, err
	}
	return h.WithContentDefaults(limits), nil
}

// SelectImages 职责：按市场限额选择、拖入或粘贴正文和评价图片；使用：市场编辑器传入剩余槽位和图片用途；边界：复用论坛预览登记，体积上限由当前市场配置决定。
// 逻辑流：校验用途与会话 => 读取市场限额 => 按来源选择或暂存图片 => 校验并统一返回受控预览。
func (s *MarketService) SelectImages(key, kind string, remaining int, paths []string, files []forumAPI.DroppedImageFileInput) ([]forumAPI.SelectedLocalFile, error) {
	if (kind != "image" && kind != "reviewImage") || remaining <= 0 || (len(paths) > 0 && len(files) > 0) {
		return nil, h.Failure("invalid", "请检查图片用途、来源和剩余数量")
	}
	limits, err := s.submissionLimits(key)
	if err != nil {
		return nil, err
	}
	count := limits.MaxDescriptionImages
	if kind == "reviewImage" {
		count = limits.MaxReviewImages
	}
	count = min(count, remaining)
	maxBytes := h.FileLimitBytes(kind, "", limits)
	if len(files) > 0 {
		return forum.StageAndRegisterDroppedImagesWithLimit(files, count, maxBytes)
	}
	if len(paths) == 0 {
		paths, err = forum.SelectImagePaths(core.GLOBAL.RuntimeContext, maxBytes)
		if err != nil {
			return nil, err
		}
	}
	return forum.InspectAndRegisterImagesWithLimit(paths, count, maxBytes)
}

// SelectCoverImage 职责：选择封面；使用：发布表单；边界：取消返回空值。
func (s *MarketService) SelectCoverImage() (*env.LibraryCandidate, error) {
	return s.selectFile("cover")
}

// StageCoverImage 职责：暂存前端 16:9 裁剪导出的 JPEG 封面并登记上传白名单；使用：创作台封面裁剪确认后调用；边界：超过容量上限时淘汰最早的自建临时目录，不触碰用户原文件。
// 逻辑流：1. 读取当前会话的封面限额并校验暂存 => 2. 登记上传白名单与暂存目录表 => 3. 超容淘汰旧暂存目录并返回候选元数据。
func (s *MarketService) StageCoverImage(jpegBase64 string) (*env.LibraryCandidate, error) {
	const maxStagedCovers = 24
	generation, subject, server, _, _, _, ok := account.VerifiedSession()
	if !ok {
		return nil, h.Failure("unauthorized", "请先登录账号")
	}
	limits, err := s.Limits(account.ScopeKey(generation, subject, server))
	if err != nil {
		return nil, err
	}
	candidate, tempDir, err := h.StageCoverJPEG(jpegBase64, limits)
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
	if err := h.ValidateBlueprintUploadSource(kind, path); err != nil {
		return nil, err
	}
	s.recordSelected(kind, path)
	return &env.LibraryCandidate{Path: path, Name: info.Name(), Size: info.Size()}, nil
}

// ListLocalLibraryCandidates 职责：枚举可发布的库资源。使用：创作台快选时复用资源库的模组合集展示名。
// 边界：仅只读查询本机市场索引，不改变候选路径，不自动上传。
func (s *MarketService) ListLocalLibraryCandidates(kind string) ([]env.LibraryCandidate, error) {
	return env.MarketCandidatesWithModDisplay(kind, func(resources []env.ModResource) {
		h.ApplyModImportDisplayMeta(resources, account.CurrentServerBaseURL())
	})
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

// UpdateResource 职责：复核作者、版本变更语义和正文图片归属后提交修订或新版本；使用：工作台编辑；边界：已上架资源按版本号高低自动区分原地修订/覆盖与发新版，不复用其他资源的图片。
// 逻辑流：1. 校验会话与作者身份 => 2. 依据本次是否上传文件/内联编码规范化来源 => 3. 已上架资源执行版本与发新版前置校验 => 4. 委托 publish 完成上传。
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
	if current.State == "takenDown" {
		return api.PublishResult{}, h.Failure("forbidden", "版务下架的资源无法编辑")
	}
	// 仅改文字时不重复设置原预设。选预设替代独立封面时明确释放旧文件，混传文件交给统一校验拒绝。
	if input.Meta.CoverPreset != "" && input.CoverPath == "" {
		if current.HasCover {
			input.Meta.RemoveCover = true
		} else if current.CoverPreset == input.Meta.CoverPreset && !input.Meta.RemoveCover {
			input.Meta.CoverPreset = ""
		}
	}
	input.Meta.ResourceType = current.ResourceType
	switch {
	case strings.TrimSpace(input.FilePath) != "":
		input.Meta.Source = "upload"
	case strings.TrimSpace(input.Meta.BlueprintCode) != "":
		input.Meta.Source = "inline"
	default:
		input.Meta.Source = current.Source
	}
	if current.State == "visible" || current.VersionNumber > 1 {
		if err := h.ValidatePublishedRevision(input.Meta, input.FilePath, current); err != nil {
			return api.PublishResult{}, err
		}
	}
	return s.publish(key, id, input, current.DescriptionImages)
}

// publish 职责：依照当前限额发送市场表单；使用：发布和修订；边界：编辑不发送创建专属字段。
// 逻辑流：检查草稿和会话 => 校验来源和体积 => 临时打包目录 => 流式上传并清理。
func (s *MarketService) publish(key string, id uint, input PublishInput, existing []api.MediaDTO) (api.PublishResult, error) {
	var result api.PublishResult
	meta, filePath, coverPath := input.Meta, input.FilePath, input.CoverPath
	limits, err := s.submissionLimits(key)
	if err != nil {
		return result, err
	}
	if err := h.ValidateMeta(&meta, id != 0, filePath != "", coverPath != "", limits); err != nil {
		return result, err
	}
	if err := h.ValidateDescription(meta, input.DescriptionImages, existing, limits); err != nil {
		return result, err
	}
	if inlineLimit := h.FileLimitBytes(meta.ResourceType, ".txt", limits); inlineLimit > 0 && int64(len(meta.BlueprintCode)) > inlineLimit {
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
	images, err := h.DescriptionParts(input.DescriptionImages, limits)
	if err != nil {
		return result, err
	}
	result, err = h.Upload(s.ctx(), key, id, meta, append(files, images...))
	if err == nil {
		h.Record("publish", result.ID)
	}
	return result, err
}
