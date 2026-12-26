package socket

// 文件职责：解析握手和控制链路回复，并清理连接错误摘要；使用：请求失败和连接拒绝反馈；边界：保留原始错误映射，重连与投影由控制器决定。

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	moderationAPI "DysonSphereBox/apiDefinition/moderation"
	mpAPI "DysonSphereBox/apiDefinition/multiplayer"
	mpConstant "DysonSphereBox/constant/multiplayer"
	"DysonSphereBox/core/diagnostics"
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

// HandshakeFailure 职责：提取升级拒绝码与可读原因；使用：拨号返回非空 HandshakeError 后调用。
// 边界：优先保留服务端错误码，缺失时使用 HTTP 状态，是否重连仍由 Permanent 判定。
func HandshakeFailure(err *HandshakeError) (int, string) {
	code := err.Code
	if code == 0 {
		code = err.Status
	}
	detail := strings.TrimSpace(err.Msg)
	if err.Status != 0 {
		message := fmt.Sprintf("WebSocket 握手被拒绝（HTTP %d）", err.Status)
		if err.Code != 0 {
			message += fmt.Sprintf("，服务器码 %d", err.Code)
		}
		if detail != "" {
			message += "：" + detail
		}
		return code, message
	}
	if detail == "" {
		detail = "WebSocket 握手未完成"
	}
	return code, detail
}

// OpenFailure 职责：提取会话握手失败的错误码和说明；使用：会话打开失败后交给控制器记录。
// 边界：无传输错误时必须提供实际回复；本地超时与断线沿用原提示，不决定是否重试。
func OpenFailure(reply *mpAPI.ReplyFrame, err error) (int, string) {
	if err == nil {
		return reply.Code, ReplyMessage(reply)
	}
	var local *LocalError
	if !errors.As(err, &local) {
		return mpConstant.CodeDisconnected, err.Error()
	}
	switch local.Code {
	case mpConstant.CodeRequestTimeout:
		return local.Code, "服务器未在规定时间内响应会话握手"
	case mpConstant.CodeDisconnected:
		return local.Code, "发送会话握手请求时控制链路已断开"
	default:
		return local.Code, err.Error()
	}
}

// CleanConnectionMessage 清洗并限制控制链路错误摘要。
// 职责：避免前端投影携带凭据或过长服务端文本；使用：保存拨号、握手和服务端断开原因。
// 边界：保留可用于排障的网络错误内容，不将摘要写入服务器协议。
func CleanConnectionMessage(message string) string {
	message = strings.TrimSpace(diagnostics.CleanText(message))
	if runes := []rune(message); len(runes) > 512 {
		message = string(runes[:512]) + "…"
	}
	return message
}
