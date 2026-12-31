package feedback

// 文件职责：将反馈固定的图片约束应用于选图、拖入和提交前复核。
// 使用：反馈服务复用论坛文件检查、受控预览和 multipart 流。
// 边界：仅清理本次拖入创建的临时副本，完整解码和像素上限由服务器验收。

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	boxAPI "DysonSphereBox/apiDefinition"
	api "DysonSphereBox/apiDefinition/feedback"
	"DysonSphereBox/core/request"
	forumHelper "DysonSphereBox/helper/forum"
)

// MaxImages 职责：限制单次反馈图片总量；使用：选图和写入；边界：留言另限两张。
const MaxImages = 4

// imageCount 职责：核对剩余槽数；使用：本地选图及上传；边界：零个剩余槽不回退到默认上限。
func imageCount(count, remaining int) error {
	limit := min(remaining, MaxImages)
	if count > limit {
		return InvalidInput("当前最多还能选择 " + strconv.Itoa(max(0, limit)) + " 张图片")
	}
	return nil
}

// inspectImage 职责：核验扩展名、文件头与体积；使用：选图、暂存及上传；边界：只接受扩展名与魔数对应的三种格式。
func inspectImage(path string, drop *api.DroppedImageInput) (forumHelper.InspectedFile, error) {
	limits := forumHelper.DefaultLimits()
	limits.Files.MaxImageBytes = 5 << 20
	if drop != nil {
		path = drop.Name
	}
	var expected string
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(path))) {
	case ".jpg", ".jpeg":
		expected = "image/jpeg"
	case ".png":
		expected = "image/png"
	case ".webp":
		expected = "image/webp"
	default:
		return forumHelper.InspectedFile{}, InvalidInput("反馈图片仅支持 JPEG、PNG、WebP 格式")
	}
	var file forumHelper.InspectedFile
	var err error
	if drop != nil {
		file, err = forumHelper.StageDroppedImageWithLimits(drop.Name, drop.ContentBase64, limits)
	} else {
		file, err = forumHelper.InspectLocalFileWithLimits("image", path, limits)
	}
	if err != nil {
		return forumHelper.InspectedFile{}, err
	}
	if file.ContentType != expected {
		if drop != nil {
			removeStagedImage(file.Path)
		}
		return forumHelper.InspectedFile{}, InvalidInput("反馈图片内容与扩展名不匹配")
	}
	return file, nil
}

// removeStagedImage 职责：回收暂存副本；使用：校验失败或撤销预览时；边界：仅接收暂存器返回的路径，不递归删除目录。
func removeStagedImage(path string) {
	_ = os.Remove(path)
	_ = os.Remove(filepath.Dir(path))
}

// PrepareImages 职责：把本机路径或拖入数据转换为草稿图片；使用：反馈选图入口；边界：任一图片失败整批回滚。
// 逻辑流：1. 核对数量 => 2. 按原顺序检查文件 => 3. 登记受控预览与临时副本回收方法。
func PrepareImages(paths []string, items []api.DroppedImageInput, maxCount int) ([]api.SelectedImage, error) {
	count := len(paths) + len(items)
	if err := imageCount(count, maxCount); err != nil {
		return nil, err
	}
	selected := make([]api.SelectedImage, 0, count)
	tokens := make([]string, 0, count)
	for i := range count {
		var path string
		var drop *api.DroppedImageInput
		if i < len(paths) {
			path = paths[i]
		} else {
			drop = &items[i-len(paths)]
		}
		file, err := inspectImage(path, drop)
		if err != nil {
			forumHelper.RevokeLocalPreviews(tokens)
			return nil, err
		}
		var cleanup func()
		if drop != nil {
			cleanup = func() { removeStagedImage(file.Path) }
		}
		token, preview := forumHelper.RegisterLocalPreviewWithCleanup(file, cleanup)
		tokens = append(tokens, token)
		selected = append(selected, api.SelectedImage{
			Path: file.Path, Name: file.Name, Size: file.Size, Ext: file.Ext,
			ContentType: file.ContentType, PreviewToken: token, PreviewURL: preview,
		})
	}
	return selected, nil
}

// DoWithImages 职责：发送反馈业务载荷；使用：发布、编辑和回复传入已剥离本机字段的 DTO；边界：无图沿用 JSON，不信任选图时的文件状态。
func DoWithImages[T any](ctx context.Context, sessionKey string, desc *boxAPI.ApiDesc, payload any, paths []string, remaining int) (result T, err error) {
	if err := imageCount(len(paths), remaining); err != nil {
		return result, err
	}
	if len(paths) == 0 {
		return Do[T](ctx, sessionKey, desc, nil, payload)
	}
	files := make([]forumHelper.MultipartFilePart, 0, len(paths))
	for _, path := range paths {
		file, err := inspectImage(path, nil)
		if err != nil {
			return result, err
		}
		files = append(files, forumHelper.MultipartFilePart{FieldName: "images", File: file})
	}
	return forumHelper.DoMultipart[T](ctx, desc, request.Input{SessionKey: sessionKey}, "payload", payload, files, requestFailure)
}
