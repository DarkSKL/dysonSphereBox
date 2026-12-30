package llm

// 文件职责：把 HTTP、兼容协议和网络错误转换为安全的用户提示。
// 使用：JSON、SSE 与请求发送共享。
// 边界：远端原始消息、地址、请求头和未知错误码不会出现在提示中。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// responseFailure 职责：解析非成功 HTTP 响应；使用：聊天协议；边界：限制错误体读取并按状态回退。
func responseFailure(response *http.Response) error {
	var parsed chatResponse
	raw, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	_ = json.Unmarshal(raw, &parsed)
	return protocolFailure(response.StatusCode, parsed.Error, response.Header.Get("Retry-After"))
}

// hasProtocolError 职责：区分协议错误和空值；使用：JSON 与 SSE 解码；边界：未知错误结构也按失败处理。
func hasProtocolError(raw json.RawMessage) bool {
	return len(raw) > 0 && string(raw) != "null"
}

// protocolFailure 职责：根据已知错误码和 HTTP 状态归类；使用：响应错误与 SSE 错误帧；边界：不回显服务端文案。
func protocolFailure(status int, raw json.RawMessage, retryAfter string) error {
	var detail struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(raw, &detail)
	var message string
	switch detail.Code {
	case "unauthorized":
		status = http.StatusUnauthorized
	case "password_change_required":
		status = http.StatusConflict
	case "invalid_request":
		status = http.StatusBadRequest
	case "model_not_available":
		message = "模型已停用或不可用，请刷新模型列表后重选"
	case "model_not_found":
		message = "未找到所选模型，请刷新模型列表后重选"
	case "request_too_large":
		status = http.StatusRequestEntityTooLarge
	case "insufficient_quota":
		status = http.StatusPaymentRequired
	case "concurrent_request_limit":
		return errors.New("当前账号已有推理请求，请等待上一条回复完成")
	case "global_concurrency_limit":
		status = http.StatusTooManyRequests
		message = "账号 AI 服务已达到全站并发上限，请稍后重试"
	case "rate_limited_rpm":
		message = "已达到每分钟请求上限，请稍后重试"
	case "rate_limited_rpd":
		message = "已达到每日请求上限，请稍后重试"
	case "ai_disabled":
		message = "账号 AI 暂未开放，请切换其他模型"
	case "upstream_error":
		status = http.StatusBadGateway
	case "upstream_timeout":
		status = http.StatusGatewayTimeout
	}
	if message == "" {
		switch status {
		case http.StatusBadRequest:
			message = "模型请求无效，请检查模型和对话内容"
		case http.StatusUnauthorized:
			message = "模型服务验证失败，请重新登录账号或检查模型凭据"
		case http.StatusConflict:
			message = "请先修改账号密码后重试"
		case http.StatusPaymentRequired:
			message = "Token 额度不足，请查看账号余额或切换其他模型"
		case http.StatusRequestEntityTooLarge:
			message = "模型请求过大，请精简会话历史"
		case http.StatusTooManyRequests:
			message = "模型请求过于频繁，请稍后重试"
		case http.StatusBadGateway:
			message = "模型上游服务异常，请稍后重试"
		case http.StatusServiceUnavailable:
			message = "模型服务暂不可用，请稍后重试或切换模型"
		case http.StatusGatewayTimeout:
			message = "模型上游响应超时，请稍后重试"
		default:
			message = "模型服务返回错误，请稍后重试"
			if status > 0 {
				message = fmt.Sprintf("模型服务返回 HTTP %d，请稍后重试", status)
			}
		}
	}
	if status == http.StatusTooManyRequests || detail.Code == "rate_limited_rpm" || detail.Code == "rate_limited_rpd" {
		if seconds := retrySeconds(retryAfter); seconds > 0 {
			message += fmt.Sprintf("（约 %d 秒后）", seconds)
		}
	}
	return errors.New(message)
}

// retrySeconds 职责：解析限流等待时间；使用：提示文案；边界：无效或已过期的头部值不显示。
func retrySeconds(value string) int64 {
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		return seconds
	}
	if retryAt, err := http.ParseTime(value); err == nil {
		return int64(time.Until(retryAt).Round(time.Second) / time.Second)
	}
	return 0
}

// ioFailure 职责：保留调用取消与时限错误语义；使用：网络及响应读取；边界：仅采信本地传输主动提供的安全文案。
func ioFailure(ctx context.Context, err error, fallback string) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return fmt.Errorf("模型请求已取消：%w", context.Canceled)
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("模型请求超时，请稍后重试：%w", context.DeadlineExceeded)
	}
	var safe interface{ PlainMessage() string }
	if errors.As(err, &safe) {
		return errors.New(safe.PlainMessage())
	}
	return errors.New(fallback)
}
