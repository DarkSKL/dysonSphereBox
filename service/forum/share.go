package forum

// 文件职责：处理公开帖子的分享链接、短码解析和分享卡片保存。
// 使用：帖子分享面板和桌面深链入口调用。
// 边界：仅在用户选定位置后写入已校验的卡片，帖子可见性由服务端确认。

import (
	"strings"

	api "DysonSphereBox/apiDefinition/forum"
	"DysonSphereBox/core"
	"DysonSphereBox/core/request"
	forumHelper "DysonSphereBox/helper/forum"
	"DysonSphereBox/helper/system/deeplink"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// CreatePostShare 生成或获取指定公开帖子的同一有效分享链接。
// 使用：已验证用户点击分享或复制；边界：正整数帖子 ID，公开可见性由服务端复核。
func (service *ForumService) CreatePostShare(postID uint) (api.PostShareResult, error) {
	input, err := forumHelper.IDInput("", postID)
	if err != nil {
		return api.PostShareResult{}, err
	}
	result, err := forumHelper.DoJSON[api.PostShareResult](service.callerContext(), api.CreatePostShareAPI, input)
	if err == nil {
		forumHelper.RecordAction("createPostShare", "获取论坛帖子分享链接", "论坛服务确认已签发有效分享链接", map[string]interface{}{"postId": postID})
	}
	return result, err
}

// ResolvePostShare 实时将 8 位 Base62 分享短码解析为公开帖子 ID。
// 使用：深链与粘贴搜索；边界：保留短码大小写，由服务端复核撤销与下架。
func (service *ForumService) ResolvePostShare(code string) (api.ShareResolveResult, error) {
	if !deeplink.ValidShareCode(code) {
		return api.ShareResolveResult{}, forumHelper.InvalidInput("分享短码必须为 8 位字母或数字")
	}
	result, err := forumHelper.DoJSON[api.ShareResolveResult](service.callerContext(), api.ResolvePostShareAPI, request.Input{
		PathParams: api.ShareCodePathParams{Code: code},
	})
	if err == nil {
		forumHelper.RecordAction("resolvePostShare", "打开论坛帖子分享链接", "论坛服务确认分享指向可见帖子", map[string]interface{}{"postId": result.PostID})
	}
	return result, err
}

// SaveShareCardImage 打开系统保存框并将前端渲染的帖子分享卡片 PNG 写入用户指定路径。
// 职责：校验 PNG 魔数与体积上限、弹出原生 .png 保存对话框并原子落盘，成功后记录操作日志。
// 使用：帖子分享弹窗点击「保存图片」时调用。
// 边界：用户取消保存返回空路径且不报错；非法 PNG 或无桌面运行时返回明确错误。
func (service *ForumService) SaveShareCardImage(name, pngBase64 string) (string, error) {
	raw, err := forumHelper.DecodeShareCardPNG(pngBase64)
	if err != nil {
		return "", err
	}
	if core.GLOBAL.RuntimeContext == nil {
		return "", forumHelper.InvalidInput("桌面运行上下文尚未就绪")
	}
	defaultName := forumHelper.SanitizeDownloadFilename(name, "forum-share-card", ".png")
	target, err := runtime.SaveFileDialog(core.GLOBAL.RuntimeContext, runtime.SaveDialogOptions{
		Title:           "保存帖子分享卡片",
		DefaultFilename: defaultName,
		Filters: []runtime.FileFilter{
			{DisplayName: "PNG 图片 (*.png)", Pattern: "*.png"},
		},
	})
	if err != nil {
		return "", forumHelper.InvalidInput("打开图片保存对话框失败")
	}
	if strings.TrimSpace(target) == "" {
		return "", nil
	}
	if err := forumHelper.WriteShareCardPNG(target, raw); err != nil {
		return "", err
	}
	forumHelper.RecordAction("saveShareCardImage", "保存论坛帖子分享卡片", "已将帖子分享卡片导出为 PNG 图片", map[string]interface{}{
		"bytes": len(raw),
	})
	return target, nil
}
