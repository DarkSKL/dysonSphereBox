package audit

// 文件职责：提供 AI 会话审计日志的公共数据容器、文本裁剪与触发者判定。
// 使用：helper/agent/audit 下 chat/llm/mcp 日志构建函数共用。
// 边界：只整理日志字段与裁剪长度，不决定业务是否记录，不读取配置或访问数据库。

import (
	"regexp"
	"strings"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/constant/logging"
	agentToolkit "DysonSphereBox/helper/agent/toolkit"
)

// 日志脱敏正则：匹配常见凭据键值、Bearer 令牌与 sk- 前缀密钥。
var (
	credentialPairPattern = regexp.MustCompile(`(?i)((?:"?(?:api[_-]?key|apikey|token|password|passwd|secret|authorization|sessionkey)"?\s*[:=]\s*"?))([^",\s}]+)`)
	bearerPattern         = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]+`)
	secretPrefixPattern   = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{8,}\b`)
)

// redactedText 对日志文本中的凭据字段与令牌进行脱敏。
// 职责：降低参数、输出与错误日志泄露密钥、密码或会话令牌的风险；使用：各日志构建函数写入文本字段前；边界：不改变非敏感业务文本，不解析二进制内容。
func redactedText(value string) string {
	if value == "" {
		return value
	}
	redacted := bearerPattern.ReplaceAllString(value, "Bearer [REDACTED]")
	redacted = credentialPairPattern.ReplaceAllString(redacted, "$1[REDACTED]")
	redacted = secretPrefixPattern.ReplaceAllString(redacted, "[REDACTED]")
	return redacted
}

// entryData 创建带 AI 会话关联字段的日志 Data。
// 职责：初始化结构化数据并写入非空的聊天会话 ID 与请求组 ID；使用：各审计记录函数入口；边界：不写入空字符串，不保留调用方可变 map。
func entryData(sessionID, groupID string) map[string]interface{} {
	data := map[string]interface{}{}
	if value := strings.TrimSpace(sessionID); value != "" {
		data["agentSessionId"] = value
	}
	if value := strings.TrimSpace(groupID); value != "" {
		data["groupId"] = value
	}
	return data
}

// handlerForGroup 根据请求组判断日志触发者。
// 职责：有用户请求组时归为用户发起，缺失时归为系统触发；使用：各审计记录函数构造 LogEntry；边界：不推断未知用户身份。
func handlerForGroup(groupID string) string {
	if strings.TrimSpace(groupID) != "" {
		return logging.User
	}
	return logging.System
}

// clippedText 按日志字节上限裁剪文本。
// 职责：保留可读内容并防止单字段过度膨胀；使用：日志正文、参数与结果字段赋值；边界：按 UTF-8 安全边界截断，未超限时原样返回。
func clippedText(value string, maxBytes int) string {
	clipped, _ := agentToolkit.TruncateBytes(value, maxBytes, agentConstant.LogTruncatedMarker)
	return clipped
}
