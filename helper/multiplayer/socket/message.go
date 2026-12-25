package socket

// 文件职责：提取控制链路安全说明；使用：请求失败和连接拒绝反馈；边界：只解析契约字段，不推断错误码。

import (
	moderationAPI "DysonSphereBox/apiDefinition/moderation"
	mpAPI "DysonSphereBox/apiDefinition/multiplayer"
	"encoding/json"
	"strings"
)

// ReplyMessage 职责：优先提取管理扩展 data.message；使用：session.open 和业务请求失败；边界：缺失或非法 data 时回退原 msg。
func ReplyMessage(reply *mpAPI.ReplyFrame) string {
	if reply == nil {
		return ""
	}
	var detail struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(reply.Data, &detail) == nil && detail.Message != "" {
		return detail.Message
	}
	return reply.Msg
}

// RoomNameFailure 职责：提取房名拒绝的作者提示；使用：联机意图回执；边界：无详情或旧服务器时返回 nil。
func RoomNameFailure(reply *mpAPI.ReplyFrame) *moderationAPI.FailureDetails {
	if reply == nil || reply.Code != mpAPI.CodeBadRoomName {
		return nil
	}
	var detail moderationAPI.FailureDetails
	if json.Unmarshal(reply.Data, &detail) != nil ||
		(detail.ErrorCode == "" && strings.TrimSpace(detail.Reason) == "" && len(detail.Suggestions) == 0) {
		return nil
	}
	return &detail
}
