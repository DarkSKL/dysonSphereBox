package forum

// 文件职责：桥接用户举报和投稿审核结果查询。
// 使用：帖子、回复和资源入口提交举报，通知中心按审核记录 ID 读取详情。
// 边界：访问权限由服务端校验，版务执行操作由 moderation.go 提供。

import (
	"strconv"
	"strings"

	api "DysonSphereBox/apiDefinition/forum"
	"DysonSphereBox/core/request"
	forumHelper "DysonSphereBox/helper/forum"
)

// PublicationReview 职责：读取当前投稿人的审核记录；使用：通知中心传入会话与十进制审核 ID；边界：ID 保持原始精度并校验结果对应原请求。
func (service *ForumService) PublicationReview(sessionKey, reviewID string) (api.PublicationReview, error) {
	id, err := strconv.ParseUint(reviewID, 10, strconv.IntSize)
	if err != nil || id == 0 || strconv.FormatUint(id, 10) != reviewID {
		return api.PublicationReview{}, forumHelper.InvalidInput("缺少有效的审核记录 ID")
	}
	call, err := forumHelper.IDInput(sessionKey, uint(id))
	if err != nil {
		return api.PublicationReview{}, err
	}
	result, err := forumHelper.DoJSON[api.PublicationReview](service.callerContext(), api.ReviewAPI, call)
	if err == nil && (uint64(result.ID) != id || result.Status == "") {
		return api.PublicationReview{}, forumHelper.InvalidInput("审核详情响应无效")
	}
	return result, err
}

// Report 提交针对帖子、回复或资源的举报。
// 职责：校验目标类型、ID 和举报理由后调用 POST /client/forum/reports。
// 使用：帖子详情页、回复项或资源卡点击举报后调用。
// 边界：TargetType 仅接受 post、reply、resource。
func (service *ForumService) Report(input api.ReportRequest) (api.IDResult, error) {
	targetType := strings.TrimSpace(input.TargetType)
	reason := strings.TrimSpace(input.Reason)
	switch targetType {
	case "post", "reply", "resource":
	default:
		return api.IDResult{}, forumHelper.InvalidInput("无效的举报目标类型")
	}
	if input.TargetID == 0 || reason == "" {
		return api.IDResult{}, forumHelper.InvalidInput("请填写举报理由")
	}
	payload := struct {
		TargetType string `json:"targetType"`
		TargetID   uint   `json:"targetId"`
		Reason     string `json:"reason"`
	}{
		TargetType: targetType,
		TargetID:   input.TargetID,
		Reason:     reason,
	}
	result, err := forumHelper.DoJSON[api.IDResult](service.callerContext(), api.ReportAPI, request.Input{
		SessionKey: input.SessionKey, Payload: payload,
	})
	if err == nil {
		forumHelper.RecordAction("report", "提交论坛举报", "论坛服务已受理举报", map[string]interface{}{
			"reportId":   result.ID,
			"targetType": targetType,
			"targetId":   input.TargetID,
		})
	}
	return result, err
}
