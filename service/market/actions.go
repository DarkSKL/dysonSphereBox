package market

// 文件职责：校验市场互动请求并记录成功操作。
// 使用：资源作者、评价人和模组玩家的登录动作。
// 边界：待审回执正常返回，最终权限和审核结果由服务端裁定。

import (
	"fmt"
	"strings"
	"unicode/utf8"

	api "DysonSphereBox/apiDefinition/market"
	h "DysonSphereBox/helper/market"
)

// TakeDownResource 职责：兼容旧的作者下架绑定；使用：旧市场入口；边界：只转发到可恢复的下架接口，绝不执行删除。
func (s *MarketService) TakeDownResource(key string, id uint) (api.PublishResult, error) {
	return s.WithdrawResource(key, id)
}

// WithdrawResource 职责：下架作者资源；使用：创作台与我的资源调用市场请求助手；边界：会话键与资源编号须有效，失败不记录成功日志。
func (s *MarketService) WithdrawResource(key string, id uint) (api.PublishResult, error) {
	in, err := h.AuthorResourceInput(key, id)
	if err != nil {
		return api.PublishResult{}, err
	}
	result, err := h.Do[api.PublishResult](s.ctx(), api.WithdrawAPI, in)
	if err == nil {
		h.Record("WithdrawResource", id)
	}
	return result, err
}

// RestoreResource 职责：重新上架作者资源；使用：创作台与我的资源调用市场请求助手；边界：校验会话键与编号，服务端复核审核状态。
func (s *MarketService) RestoreResource(key string, id uint) (api.PublishResult, error) {
	in, err := h.AuthorResourceInput(key, id)
	if err != nil {
		return api.PublishResult{}, err
	}
	result, err := h.Do[api.PublishResult](s.ctx(), api.RestoreAPI, in)
	if err == nil {
		h.Record("RestoreResource", id)
	}
	return result, err
}

// DeleteResource 职责：彻底删除作者资源；使用：创作台与我的资源确认后调用；边界：校验会话键与编号，旧服务端返回的下架回执不能视为删除成功。
func (s *MarketService) DeleteResource(key string, id uint) (api.DeleteResourceResult, error) {
	in, err := h.AuthorResourceInput(key, id)
	if err != nil {
		return api.DeleteResourceResult{}, err
	}
	result, err := h.Do[api.DeleteResourceResult](s.ctx(), api.DeleteAPI, in)
	if err != nil {
		return api.DeleteResourceResult{}, err
	}
	if !result.Deleted || result.ID != id {
		return api.DeleteResourceResult{}, h.Failure("requestFailed", "服务器未确认资源已删除，请刷新后查看")
	}
	h.Record("DeleteResource", id)
	return result, nil
}

// SetResourceLike 职责：设置资源点赞；使用：资源市场和模组页；边界：需验证会话，失败不写成功日志。
func (s *MarketService) SetResourceLike(key string, id uint, liked bool) (api.LikeResult, error) {
	if id == 0 {
		return api.LikeResult{}, h.Failure("invalid", "目标编号无效")
	}

	in := h.Input(key, id)
	in.Payload = api.LikeInput{Liked: liked}
	result, err := h.Do[api.LikeResult](s.ctx(), api.LikeAPI, in)
	if err == nil {
		h.Record("SetResourceLike", id)
	}
	return result, err
}

// ReviewSubmitInput 职责：收集评价内容与配图变更；使用：新版评价编辑器；边界：仅发送保留的编号，不透传本机路径。
type ReviewSubmitInput struct {
	// Rating 职责：记录评分；使用：评价提交；边界：一至五星。
	Rating int `json:"rating"`
	// Body 职责：记录含表情的正文；使用：评价提交；边界：逻辑长度一至一千。
	Body string `json:"body"`
	// KeepImageIDs 职责：显式保留原图；使用：评价修改；边界：空数组表示清空。
	KeepImageIDs []uint `json:"keepImageIds"`
	// ImagePaths 职责：本次新增配图；使用：按顺序上传；边界：需通过受控预览复核。
	ImagePaths []string `json:"imagePaths"`
}

// UpsertReview 职责：提交评价和配图；使用：资源详情评价编辑器；边界：保留的原图与新增图片合计受市场评价配图限额约束。
func (s *MarketService) UpsertReview(key string, id uint, input ReviewSubmitInput) (api.ReviewResult, error) {
	if id == 0 {
		return api.ReviewResult{}, h.Failure("invalid", "目标编号无效")
	}
	limits, err := s.submissionLimits(key)
	if err != nil {
		return api.ReviewResult{}, err
	}
	body := strings.TrimSpace(input.Body)
	if input.Rating < 1 || input.Rating > 5 || body == "" || !h.ValidLightText(body, 1000, 1500, limits.MaxReviewEmojis) {
		return api.ReviewResult{}, h.Failure("invalid", fmt.Sprintf("请给出一至五星和 1 至 1000 字评价，最多 %d 个表情", limits.MaxReviewEmojis))
	}
	meta := api.ReviewRequest{Rating: input.Rating, Body: body, KeepImageIDs: input.KeepImageIDs}
	files, err := h.ReviewParts(input.KeepImageIDs, input.ImagePaths, limits)
	if err != nil {
		return api.ReviewResult{}, err
	}
	result, err := h.SubmitReview(s.ctx(), key, id, meta, files)
	if err == nil {
		if result.Review != nil && result.Review.Images == nil {
			result.Review.Images = []api.MediaDTO{}
		}
		h.Record("UpsertReview", id)
	}
	return result, err
}

// DeleteMyReview 职责：撤回本人评价；使用：资源市场和模组页；边界：需验证会话，失败不写成功日志。
func (s *MarketService) DeleteMyReview(key string, id uint) (api.ReviewResult, error) {
	if id == 0 {
		return api.ReviewResult{}, h.Failure("invalid", "目标编号无效")
	}

	in := h.Input(key, id)

	result, err := h.Do[api.ReviewResult](s.ctx(), api.DeleteReviewAPI, in)
	if err == nil {
		h.Record("DeleteMyReview", id)
	}
	return result, err
}

// ReplyReview 职责：提交或修改作者回复；使用：资源市场和模组页；边界：需验证会话，失败不写成功日志。
func (s *MarketService) ReplyReview(key string, id uint, reply string) (api.ResourceReviewDTO, error) {
	if id == 0 {
		return api.ResourceReviewDTO{}, h.Failure("invalid", "目标编号无效")
	}
	limits, err := s.submissionLimits(key)
	if err != nil {
		return api.ResourceReviewDTO{}, err
	}
	reply = strings.TrimSpace(reply)
	if reply == "" || !h.ValidLightText(reply, 500, 800, limits.MaxReplyEmojis) {
		return api.ResourceReviewDTO{}, h.Failure("invalid", fmt.Sprintf("请输入 1 至 500 字回复，最多 %d 个表情", limits.MaxReplyEmojis))
	}
	in := h.Input(key, id)
	in.Payload = api.ReplyInput{Reply: reply}
	result, err := h.Do[api.ResourceReviewDTO](s.ctx(), api.ReplyAPI, in)
	if err == nil {
		if result.Images == nil {
			result.Images = []api.MediaDTO{}
		}
		h.Record("ReplyReview", id)
	}
	return result, err
}

// DeleteReviewReply 职责：删除本人作者回复；使用：资源市场和模组页；边界：需验证会话，失败不写成功日志。
func (s *MarketService) DeleteReviewReply(key string, id uint) (api.ResourceReviewDTO, error) {
	if id == 0 {
		return api.ResourceReviewDTO{}, h.Failure("invalid", "目标编号无效")
	}

	in := h.Input(key, id)

	result, err := h.Do[api.ResourceReviewDTO](s.ctx(), api.DeleteReplyAPI, in)
	if err == nil {
		if result.Images == nil {
			result.Images = []api.MediaDTO{}
		}
		h.Record("DeleteReviewReply", id)
	}
	return result, err
}

// CreateShare 职责：签发或复用分享短码；使用：资源市场和模组页；边界：需验证会话，失败不写成功日志。
func (s *MarketService) CreateShare(key string, id uint) (api.ShareResult, error) {
	if id == 0 {
		return api.ShareResult{}, h.Failure("invalid", "目标编号无效")
	}

	in := h.Input(key, id)

	result, err := h.Do[api.ShareResult](s.ctx(), api.ShareAPI, in)
	if err == nil {
		h.Record("CreateShare", id)
	}
	return result, err
}

// ReportTarget 职责：举报资源或评价；使用：资源市场和模组页；边界：需验证会话，失败不写成功日志。
func (s *MarketService) ReportTarget(key string, targetType string, id uint, reason string) (api.ReportResult, error) {
	if id == 0 {
		return api.ReportResult{}, h.Failure("invalid", "目标编号无效")
	}
	reason = strings.TrimSpace(reason)
	if (targetType != "resource" && targetType != "review") || utf8.RuneCountInString(reason) < 5 || utf8.RuneCountInString(reason) > 500 {
		return api.ReportResult{}, h.Failure("invalid", "请选择目标并填写 5 至 500 字举报理由")
	}
	in := h.Input(key, 0)
	in.Payload = api.ReportInput{TargetType: targetType, TargetID: id, Reason: reason}
	result, err := h.Do[api.ReportResult](s.ctx(), api.ReportAPI, in)
	if err == nil {
		h.Record("ReportTarget", id)
	}
	return result, err
}

// SetModLike 职责：设置跨版本模组点赞；使用：资源市场和模组页；边界：需验证会话，失败不写成功日志。
func (s *MarketService) SetModLike(key string, modKey, displayName string, liked bool) (api.LikeResult, error) {
	if !h.ValidModKey(modKey) {
		return api.LikeResult{}, h.Failure("invalid", "模组键无效")
	}

	in := h.Input(key, 0)
	in.Payload = api.LikeInput{ModKey: modKey, DisplayName: displayName, Liked: liked}
	result, err := h.Do[api.LikeResult](s.ctx(), api.ModLikeAPI, in)
	if err == nil {
		h.Record("SetModLike", 0)
	}
	return result, err
}

// VoteModCategories 职责：提交模组分类建议；使用：资源市场和模组页；边界：需验证会话，失败不写成功日志。
func (s *MarketService) VoteModCategories(key string, modKey, displayName string, categoryIDs []uint) (api.ModMetaItemDTO, error) {
	if !h.ValidModKey(modKey) {
		return api.ModMetaItemDTO{}, h.Failure("invalid", "模组键无效")
	}
	if !h.ValidCategories(categoryIDs) {
		return api.ModMetaItemDTO{}, h.Failure("invalid", "请选择最多两个不同分类")
	}
	if categoryIDs == nil {
		categoryIDs = []uint{}
	}
	in := h.Input(key, 0)
	in.Payload = api.VoteInput{ModKey: modKey, DisplayName: displayName, CategoryIDs: categoryIDs}
	result, err := h.Do[api.ModMetaItemDTO](s.ctx(), api.VoteAPI, in)
	if err == nil {
		h.Record("VoteModCategories", 0)
	}
	return result, err
}
