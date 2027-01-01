package toolkit

// 文件职责：提供 Agent 工具层通用的参数解码、JSON Schema 构造与结果截断工具。
// 使用：agent/tools 下的适配器和插件复用统一的校验与裁剪。
// 边界：只做与业务无关的通用处理，不访问服务、数据库或文件系统。

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
)

// Decode 职责：解析工具参数，拒绝未知字段和尾随数据。
// 使用：每个工具 Handler 入口调用；边界：空参数按空对象处理，非法 JSON 或额外字段返回中文错误。
func Decode(args json.RawMessage, out any) error {
	trimmed := bytes.TrimSpace(args)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		trimmed = []byte("{}")
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		return errors.New("工具参数格式不正确：" + err.Error())
	}
	// 已裁掉两端空白，单次解码结束位置必须等于总长度，避免预先扫描整个对象两次。
	if decoder.InputOffset() != int64(len(trimmed)) {
		return errors.New("工具参数必须是单个 JSON 对象")
	}
	return nil
}

// Schema 职责：构造对象类型 JSON Schema。
// 使用：注册工具时描述输入；边界：固定 additionalProperties=false，required 为空时省略必填字段。
func Schema(properties map[string]any, required ...string) json.RawMessage {
	object := map[string]any{
		"type":                 "object",
		"properties":           properties,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		object["required"] = required
	}
	raw, _ := json.Marshal(object)
	return raw
}

// TruncateBytes 职责：按字节上限截断文本并追加标记。
// 使用：工具结果与日志摘要裁剪；边界：按 UTF-8 安全边界截断，未超限时原样返回。
func TruncateBytes(text string, maxBytes int, marker string) (string, bool) {
	if maxBytes <= 0 || len(text) <= maxBytes {
		return text, false
	}
	cut := maxBytes
	for cut > 0 && (text[cut]&0xC0) == 0x80 {
		cut--
	}
	return text[:cut] + marker, true
}

// Shorten 职责：截断字符串到指定字符数并追加省略号。
// 使用：描述、警告等摘要字段裁剪；边界：按 rune 计数，未超限时原样返回。
func Shorten(text string, maxRunes int) string {
	runes := []rune(strings.TrimSpace(text))
	if maxRunes <= 0 || len(runes) <= maxRunes {
		return string(runes)
	}
	return string(runes[:maxRunes]) + "…"
}
