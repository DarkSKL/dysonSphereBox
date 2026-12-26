package forum

// 文件职责：处理编辑器的本地附件选择、拖入和受控预览。
// 使用：发帖与回复编辑器选择图片、视频和游戏资源，编辑结束时释放预览。
// 边界：保留单选和多选入口，校验与暂存交给论坛辅助层，不在此发布或导入资源。

import (
	api "DysonSphereBox/apiDefinition/forum"
	"DysonSphereBox/core"
	forumHelper "DysonSphereBox/helper/forum"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// ReadLocalBlueprintText 职责：向工程图封面渲染器提供本地工厂蓝图；使用：仅首份蓝图取码；边界：只读 .txt，不返回普通文本。
func (service *ForumService) ReadLocalBlueprintText(path string) (string, error) {
	return forumHelper.LocalBlueprintText(path)
}

// SelectImages 打开系统多文件对话框选择正文图片并注册受控本地预览。
// 职责：选择 JPEG/PNG/GIF/WebP 图片、校验当前会话单图上限并生成编辑器预览地址。
// 使用：发帖或回复编辑器点击「插入图片」时按剩余张数调用。
// 边界：用户取消返回 Canceled=true；任一文件不合规时返回明确校验错误。
func (service *ForumService) SelectImages(maxCount int) (api.MediaSelectionResult, error) {
	limits := forumHelper.ActiveLimits("").Files
	maxBytes := limits.MaxImageBytes
	if limits.UnlimitedSingleFileSize {
		maxBytes = 0
	}
	paths, err := forumHelper.SelectImagePaths(core.GLOBAL.RuntimeContext, maxBytes)
	if err != nil {
		return api.MediaSelectionResult{}, err
	}
	if len(paths) == 0 {
		return api.MediaSelectionResult{Files: []api.SelectedLocalFile{}, Canceled: true}, nil
	}
	selected, err := forumHelper.InspectAndRegisterImages(paths, maxCount)
	if err != nil {
		return api.MediaSelectionResult{}, err
	}
	return api.MediaSelectionResult{Files: selected, Canceled: false}, nil
}

// SelectCropImage 通过桌面窗口打开原生单图选择器并注册本地预览。
// 职责：供头像、个人主页封面和帖子封面从同一桌面入口选图。
// 使用：裁剪组件取得预览地址后读取原图，并在读取完成后释放预览令牌。
// 边界：取消选择时返回空结果，所选原图仅用于本地裁剪。
func (service *ForumService) SelectCropImage(kind string) (api.SelectedLocalFile, error) {
	if core.GLOBAL.RuntimeContext == nil {
		return api.SelectedLocalFile{}, forumHelper.InvalidInput("桌面运行上下文尚未就绪")
	}
	var title string
	switch kind {
	case "avatar":
		title = "选择个人头像"
	case "authorBanner":
		title = "选择个人主页封面"
	case "postCover":
		title = "选择帖子封面"
	case "resourceCover":
		title = "选择资源封面"
	default:
		return api.SelectedLocalFile{}, forumHelper.InvalidInput("不支持的图片用途")
	}
	path, err := runtime.OpenFileDialog(core.GLOBAL.RuntimeContext, runtime.OpenDialogOptions{
		Title: title,
		Filters: []runtime.FileFilter{
			{DisplayName: "支持的图片 (*.jpg;*.jpeg;*.png;*.webp;*.gif;*.bmp)", Pattern: "*.jpg;*.jpeg;*.png;*.webp;*.gif;*.bmp"},
		},
	})
	if err != nil {
		return api.SelectedLocalFile{}, forumHelper.InvalidInput("打开图片选择器失败")
	}
	if path == "" {
		return api.SelectedLocalFile{}, nil
	}
	file, err := forumHelper.InspectLocalFile("cropImage", path)
	if err != nil {
		return api.SelectedLocalFile{}, err
	}
	token, previewURL := forumHelper.RegisterLocalPreview(file)
	return api.SelectedLocalFile{
		Name:         file.Name,
		Size:         file.Size,
		Ext:          file.Ext,
		ContentType:  file.ContentType,
		PreviewURL:   previewURL,
		PreviewToken: token,
	}, nil
}

// PrepareImages 校验拖入编辑器的本地图片路径并注册受控本地预览。
// 职责：供发帖与回复编辑器在收到 Wails 拖入的真实磁盘路径后执行与系统选图完全一致的格式/体积校验与预览登记。
// 使用：前端监听文件拖入并在解析到本机路径后调用。
// 边界：不复制原文件，单次最多校验 maxCount（不超过当前生效发帖图片上限）张；任一文件不合规时返回明确校验错误并回滚本批次预览令牌。
func (service *ForumService) PrepareImages(paths []string, maxCount int) (api.MediaSelectionResult, error) {
	selected, err := forumHelper.InspectAndRegisterImages(paths, maxCount)
	if err != nil {
		return api.MediaSelectionResult{}, err
	}
	return api.MediaSelectionResult{Files: selected, Canceled: len(selected) == 0}, nil
}

// StageDroppedImages 在无法直接解析磁盘路径时暂存拖入图片并注册受控本地预览。
// 职责：为浏览器拖图或无磁盘路径的虚拟拖入文件提供安全的便携版临时落盘与魔数校验。
// 使用：前端在 Wails 无法返回真实文件路径时作为回退通道调用。
// 边界：按当前生效单图上限校验，仅接受 JPEG/PNG/GIF/WebP；失败时自动清理本批次临时文件与预览令牌。
func (service *ForumService) StageDroppedImages(input api.StageDroppedImagesRequest) (api.MediaSelectionResult, error) {
	selected, err := forumHelper.StageAndRegisterDroppedImages(input.Files, input.MaxCount)
	if err != nil {
		return api.MediaSelectionResult{}, err
	}
	return api.MediaSelectionResult{Files: selected, Canceled: len(selected) == 0}, nil
}

// SelectVideo 职责：选择单个视频；使用：旧编辑器兼容；边界：只接受 MP4。
func (service *ForumService) SelectVideo() (api.MediaSelectionResult, error) {
	return service.selectFiles("video", false)
}

// SelectVideos 职责：批量选择视频；使用：正文编辑器；边界：仅允许多附件时启用多选。
func (service *ForumService) SelectVideos() (api.MediaSelectionResult, error) {
	return service.selectFiles("video", true)
}

// SelectResourceFile 职责：选择单个资源；使用：旧编辑器兼容；边界：仅选择本机文件。
func (service *ForumService) SelectResourceFile(kind string) (api.MediaSelectionResult, error) {
	return service.selectFiles(kind, false)
}

// SelectResourceFiles 职责：批量选择托管资源；使用：蓝图、模组和存档弹窗；边界：回复端只可提交蓝图。
func (service *ForumService) SelectResourceFiles(kind string) (api.MediaSelectionResult, error) {
	return service.selectFiles(kind, true)
}

// selectFiles 职责：复用单选与多选的原生对话框；使用：按类型过滤并复核；边界：批次全部有效后才注册预览。
func (service *ForumService) selectFiles(kind string, multiple bool) (api.MediaSelectionResult, error) {
	ctx := core.GLOBAL.RuntimeContext
	if ctx == nil {
		return api.MediaSelectionResult{}, forumHelper.InvalidInput("桌面运行上下文尚未就绪")
	}
	limits := forumHelper.ActiveLimits("")
	var title, pattern string
	var size int64
	switch kind {
	case "video":
		title, pattern, size = "MP4 视频", "*.mp4", limits.Files.MaxVideoBytes
	case "blueprint":
		title, pattern, size = "蓝图文本文件（UTF-8）", "*.txt", limits.Files.MaxBlueprintBytes
	case "mod":
		title, pattern, size = "模组压缩包", "*.zip", limits.Files.MaxModBytes
	case "save":
		title, pattern, size = "戴森球主存档", "*.dsv", limits.Files.MaxSaveBytes
	default:
		return api.MediaSelectionResult{}, forumHelper.InvalidInput("不支持的资源文件类型")
	}
	opts := runtime.OpenDialogOptions{Title: "选择" + title, Filters: []runtime.FileFilter{{DisplayName: title + " (" + pattern + ")", Pattern: pattern}}}
	if !limits.Files.UnlimitedSingleFileSize {
		opts.Title += "（不超过 " + forumHelper.FormatByteLimit(size) + "）"
	}
	var paths []string
	var err error
	if multiple && (limits.Post.UnlimitedResources || kind == "blueprint" && limits.Reply.UnlimitedResources) {
		paths, err = runtime.OpenMultipleFilesDialog(ctx, opts)
	} else {
		var path string
		path, err = runtime.OpenFileDialog(ctx, opts)
		if path != "" {
			paths = []string{path}
		}
	}
	if err != nil {
		return api.MediaSelectionResult{}, forumHelper.InvalidInput("打开文件选择器失败")
	}
	files := make([]api.SelectedLocalFile, 0, len(paths))
	for _, path := range paths {
		file, inspectErr := forumHelper.InspectLocalFileWithLimits(kind, path, limits)
		if inspectErr != nil {
			return api.MediaSelectionResult{}, inspectErr
		}
		files = append(files, api.SelectedLocalFile{Path: file.Path, Name: file.Name, Size: file.Size, Ext: file.Ext, ContentType: file.ContentType})
	}
	if kind == "video" || kind == "blueprint" {
		for i, file := range files {
			token, url := forumHelper.RegisterLocalPreview(forumHelper.InspectedFile{Path: file.Path, Name: file.Name, ContentType: file.ContentType})
			files[i].PreviewToken = token
			if kind == "video" {
				files[i].PreviewURL = url
			}
		}
	}
	return api.MediaSelectionResult{Files: files, Canceled: len(files) == 0}, nil
}

// ReleaseLocalPreviews 释放编辑器不再需要的本地媒体预览令牌。
// 职责：转发清理请求到 helper/forum 的受控预览注册表。
// 使用：编辑器移除图片/视频、发布成功或离开时调用。
// 边界：仅释放内存映射，不修改本地文件。
func (service *ForumService) ReleaseLocalPreviews(tokens []string) error {
	forumHelper.RevokeLocalPreviews(tokens)
	return nil
}
