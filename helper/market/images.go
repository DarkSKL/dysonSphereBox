package market

// 文件职责：核对已选或已暂存图片并生成市场表单附件。
// 使用：发布正文与评价提交复用论坛本地预览和 multipart 文件读取。
// 边界：路径只在本机使用，不复制原文件、不上传失效预览或绕开格式限制。

import (
	"encoding/binary"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	api "DysonSphereBox/apiDefinition/market"
	"DysonSphereBox/helper/forum"
)

// PublishImageInput 职责：把工作台中的一个插图槽绑定到本机文件；使用：Wails 发布请求；边界：不属于服务端 meta。
type PublishImageInput struct {
	// Slot 职责：对应独立正文标记；使用：multipart 字段；边界：仅 image1 至当前配置允许的最大编号。
	Slot string `json:"slot"`
	// FilePath 职责：标识已选择图片；使用：复核文件状态；边界：不允许未登记路径。
	FilePath string `json:"filePath"`
}

// imageTypes 职责：核对扩展名与图片魔数；使用：表单提交；边界：不允许 SVG、BMP 或其他附件。
var imageTypes = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp"}

// inspectImage 职责：复查论坛预览登记、文件限额与可解码性；使用：提交前逐张检查；边界：WebP 仅校验 RIFF 容器，最终解码由 WebView 和服务端完成。
// 逻辑流：核对本机登记 => 复用论坛魔数校验 => 检查图片结构 => 交给流式表单。
func inspectImage(path string, limit int64) (forum.InspectedFile, error) {
	var empty forum.InspectedFile
	if !filepath.IsAbs(path) || !forum.HasMarketImagePreview(path) {
		return empty, Failure("invalidFile", "图片预览已失效，请重新附加图片")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return empty, Failure("invalidFile", "图片不存在或不是普通文件，请重新附加")
	}
	if info.Size() > limit {
		return empty, Failure("fileTooLarge", "单张图片不能超过 "+forum.FormatByteLimit(limit))
	}
	file, err := forum.InspectImageWithLimit(path, limit)
	if err != nil {
		return empty, err
	}
	if imageTypes[file.Ext] != file.ContentType {
		return empty, Failure("invalidFile", "图片扩展名与内容不符")
	}
	src, err := os.Open(path)
	if err != nil {
		return empty, Failure("invalidFile", "无法读取所选图片")
	}
	defer src.Close()
	if file.ContentType == "image/webp" {
		var header [20]byte
		_, readErr := io.ReadFull(src, header[:])
		chunk, size := string(header[12:16]), int64(binary.LittleEndian.Uint32(header[16:]))
		if readErr != nil || string(header[:4]) != "RIFF" || string(header[8:12]) != "WEBP" || int64(binary.LittleEndian.Uint32(header[4:8]))+8 != file.Size ||
			(chunk != "VP8 " && chunk != "VP8L" && chunk != "VP8X") || size == 0 || size+20 > file.Size {
			return empty, Failure("invalidFile", "WebP 图片容器不完整")
		}
		return file, nil
	}
	cfg, format, err := image.DecodeConfig(io.LimitReader(src, limit))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || "image/"+format != file.ContentType {
		return empty, Failure("invalidFile", "无法解析图片格式")
	}
	// 限制本机解码分配，超高分辨率文件仅预检配置，交由服务端按实际像素策略验收。
	if cfg.Width <= (16<<20)/cfg.Height {
		if _, err := src.Seek(0, io.SeekStart); err != nil {
			return empty, Failure("invalidFile", "图片读取失败")
		}
		if _, _, err := image.Decode(io.LimitReader(src, limit)); err != nil {
			return empty, Failure("invalidFile", "图片内容损坏，无法解码")
		}
	}
	return file, nil
}

// DescriptionParts 职责：准备已绑定的正文图片；使用：资源发布或修订；边界：保留槽号空隙，旧图仅按编号引用。
func DescriptionParts(images []PublishImageInput, limits api.LimitsDTO) ([]forum.MultipartFilePart, error) {
	if len(images) > limits.MaxDescriptionImages {
		return nil, Failure("invalid", fmt.Sprintf("资源说明最多附加 %d 张图片", limits.MaxDescriptionImages))
	}
	parts := make([]forum.MultipartFilePart, 0, len(images))
	limit := FileLimitBytes("image", "", limits)
	for _, entry := range images {
		file, err := inspectImage(entry.FilePath, limit)
		if err != nil {
			return nil, err
		}
		parts = append(parts, forum.MultipartFilePart{FieldName: entry.Slot, File: file})
	}
	return parts, nil
}

// ReviewParts 职责：验证保留编号并准备本机配图；使用：评价提交；边界：新旧图合计遵循评价配图上限，新图从 image1 起连续编号。
func ReviewParts(ids []uint, paths []string, limits api.LimitsDTO) ([]forum.MultipartFilePart, error) {
	if len(paths)+len(ids) > limits.MaxReviewImages {
		return nil, Failure("invalid", fmt.Sprintf("每条评价最多保留和上传 %d 张图片", limits.MaxReviewImages))
	}
	seen := make(map[uint]bool)
	for _, id := range ids {
		if id == 0 || seen[id] {
			return nil, Failure("invalid", "保留的评价图片编号无效或重复")
		}
		seen[id] = true
	}
	parts := make([]forum.MultipartFilePart, 0, len(paths))
	limit := FileLimitBytes("reviewImage", "", limits)
	for i, path := range paths {
		file, err := inspectImage(strings.TrimSpace(path), limit)
		if err != nil {
			return nil, err
		}
		parts = append(parts, forum.MultipartFilePart{FieldName: "image" + strconv.Itoa(i+1), File: file})
	}
	return parts, nil
}
