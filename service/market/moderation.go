package market

// 文件职责：提供资源市场的快捷治理绑定。
// 使用：资源详情和评价区提交带理由的治理操作。
// 边界：作者自助操作走原接口，仅在治理成功时记录动作和目标编号，不记录理由。

import (
	marketapi "DysonSphereBox/apiDefinition/market"
	h "DysonSphereBox/helper/market"
)

// ModerateTakeDownResource 职责：提交治理下架；使用：资源详情确认后调用；边界：校验编号和理由，权限及作者保护由服务器裁定。
func (s *MarketService) ModerateTakeDownResource(id uint, reason string) (*marketapi.ResourceState, error) {
	reason, err := h.ValidateModeration(id, reason)
	if err != nil {
		return nil, err
	}
	result, err := h.DoModeration[marketapi.ResourceState](s.ctx(), marketapi.ModerateTakeDownAPI, id,
		marketapi.ModerateTakeDownRequest{Reason: reason})
	if err == nil {
		h.Record("moderation.takeDown", id)
	}
	return result, err
}

// ModerateHideReview 职责：隐藏评价或作者回复；使用：评价区按回执更新评分；边界：目标缺省为评价，回复也使用所属评价编号。
func (s *MarketService) ModerateHideReview(reviewID uint, target string, reason string) (*marketapi.ModerateHideReviewResult, error) {
	if target == "" {
		target = "review"
	}
	if target != "review" && target != "reply" {
		return nil, h.Failure("invalid", "请选择要隐藏的评价或作者回复")
	}
	reason, err := h.ValidateModeration(reviewID, reason)
	if err != nil {
		return nil, err
	}
	result, err := h.DoModeration[marketapi.ModerateHideReviewResult](s.ctx(), marketapi.ModerateHideReviewAPI, reviewID,
		marketapi.ModerateHideReviewRequest{Target: target, Reason: reason})
	if err == nil {
		h.Record("moderation.hide."+target, reviewID)
	}
	return result, err
}
