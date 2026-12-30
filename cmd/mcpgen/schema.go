package main

// 文件职责：校验名称、参数和内联 Schema。使用：业务注释解析。边界：不加载外部引用。

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// splitParamTag 职责：拆分 @MCP:param 的参数名与 JSON 片段。
// 使用：buildRecord；边界：参数名与 JSON 之间至少需要一个空白，JSON 可包含空白。
func splitParamTag(value string) (string, string, bool) {
	trimmed := strings.TrimSpace(value)
	index := strings.IndexAny(trimmed, " \t")
	if index <= 0 {
		return "", "", false
	}
	name := strings.TrimSpace(trimmed[:index])
	fragment := strings.TrimSpace(trimmed[index+1:])
	if !validIdentifier(name) || fragment == "" {
		return "", "", false
	}
	return name, fragment, true
}

// compactJSON 校验并规范化 JSON 文本。
// 职责：保证标签中的 JSON 合法，并通过编码器排序对象键、去除多余空白。
// 使用：buildRecord 处理 @MCP:param 与 @MCP:schema。
// 边界：不改变 JSON 语义，保留数字原始精度，不接受追加的第二个 JSON 值。
func compactJSON(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("JSON 为空")
	}
	decoder := json.NewDecoder(strings.NewReader(trimmed))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return "", err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		if err == nil {
			return "", fmt.Errorf("JSON 只能包含单个值")
		}
		return "", err
	}
	normalized, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(normalized), nil
}

// buildSchema 职责：根据注释拼接最终输入 JSON Schema。
// 使用：buildRecord；边界：无参数时生成空对象并固定 additionalProperties=false；整体 schema 原样保留其约束。
func buildSchema(params map[string]string, required []string, schemaRaw string) (string, error) {
	if schemaRaw != "" {
		return schemaRaw, nil
	}
	properties := make(map[string]json.RawMessage, len(params))
	for name, raw := range params {
		properties[name] = json.RawMessage(raw)
	}
	object := map[string]any{
		"type":                 "object",
		"properties":           properties,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		object["required"] = required
	}
	raw, err := json.Marshal(object)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// validToolName 职责：判断工具名是否符合 snake_case 约束。
// 使用：buildRecord；边界：仅允许小写字母开头及小写字母、数字、下划线。
func validToolName(name string) bool {
	if name == "" {
		return false
	}
	for index, char := range name {
		if char >= 'a' && char <= 'z' {
			continue
		}
		if index > 0 && (char == '_' || (char >= '0' && char <= '9')) {
			continue
		}
		return false
	}
	return true
}

// validIdentifier 职责：判断是否为合法 Go 标识符。
// 使用：校验 @MCP:handler 与 @MCP:param；边界：不检查关键字。
func validIdentifier(value string) bool {
	if value == "" {
		return false
	}
	for index, char := range value {
		if char == '_' || (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') {
			continue
		}
		if index > 0 && char >= '0' && char <= '9' {
			continue
		}
		return false
	}
	return true
}
