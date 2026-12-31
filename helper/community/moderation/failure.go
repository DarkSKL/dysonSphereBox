package moderation

// 文件职责：将同步审核拦截转换为 Wails 可解析的错误。
// 使用：社区各领域、账号和共创请求层；边界：仅接受协议声明的作者可见错误。

import (
	"encoding/json"
	"strings"

	api "DysonSphereBox/apiDefinition/moderation"
)

// Failure 职责：保持现有错误外壳并携带审核详情；使用：Wails 拒绝值；边界：仅包含可展示的字段。
type Failure struct {
	// Reason 职责：提供稳定错误码；使用：既有错误分支；边界：为已识别的审核错误码。
	Reason string `json:"reason"`
	// Message 职责：提供可读提示；使用：既有提示组件；边界：缺少审核原因时提供本地文案。
	Message string `json:"message"`
	// Data 职责：保留原协议审核字段；使用：表单指向字段和建议；边界：只保留约定字段。
	Data api.FailureDetails `json:"data"`
}

// Error 职责：实现 error；使用：Wails 序列化拒绝值；边界：同时保留旧外壳和审核详情。
func (f *Failure) Error() string {
	payload, _ := json.Marshal(f)
	return string(payload)
}

// DecodeFailure 职责：识别前置校验和关键词拦截；使用：先于领域错误映射调用；边界：其他错误继续原有路径。
func DecodeFailure(code int, raw json.RawMessage) *Failure {
	if code != 7 {
		return nil
	}
	var data api.FailureDetails
	if json.Unmarshal(raw, &data) != nil {
		return nil
	}
	var message string
	switch data.ErrorCode {
	case "MODERATION_PRECHECK_FAILED":
		message = "发布前请先补充必要信息"
	case "MODERATION_KEYWORD_BLOCKED":
		message = "提交内容未通过关键词校验，请修改后重试"
	default:
		return nil
	}
	if reason := strings.TrimSpace(data.Reason); reason != "" {
		message = reason
	}
	return &Failure{Reason: data.ErrorCode, Message: message, Data: data}
}
