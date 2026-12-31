package llm

// 文件职责：接收同一请求的实际计量。使用：流式末帧及完整回复。
// 边界：不修改请求协议，不用估算补缺。

import "encoding/json"

// Usage 职责：保留用量缺失语义；使用：诊断及预算结算；边界：缓存命中包含在输入中。
type Usage struct {
	Input  *int64 // 输入。
	Cached *int64 // 命中。
	Output *int64 // 输出。
}

// merge 职责：更新最近累计计量；使用：每个带 usage 的回包；边界：异常值按缺失处理。
func (u *Usage) merge(raw json.RawMessage) {
	if u == nil || len(raw) == 0 {
		return
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return
	}
	read := func(key string) *int64 {
		var n *int64
		if json.Unmarshal(fields[key], &n) != nil || n == nil || *n < 0 {
			return nil
		}
		return n
	}
	input, output, hit := read("prompt_tokens"), read("completion_tokens"), read("prompt_cache_hit_tokens")
	if input == nil {
		input = read("input_tokens")
	}
	if output == nil {
		output = read("output_tokens")
	}
	if hit == nil {
		var detail struct {
			Cached *int64 `json:"cached_tokens"`
		}
		if json.Unmarshal(fields["prompt_tokens_details"], &detail) == nil {
			hit = detail.Cached
		}
	}
	if input != nil || output != nil {
		if input == nil || hit != nil && (*hit < 0 || *hit > *input) {
			hit = nil
		}
		*u = Usage{Input: input, Cached: hit, Output: output}
	}
}

// toolEnvelopes 职责：复用协议包装；使用：发包和计量；边界：不含业务组元数据。
func toolEnvelopes(defs []ToolDef) []ToolDefEnvelope {
	wrapped := make([]ToolDefEnvelope, 0, len(defs))
	for _, d := range defs {
		wrapped = append(wrapped, ToolDefEnvelope{Type: "function", Function: d})
	}
	return wrapped
}

// DefinitionBytes 职责：统计最终工具数组实际长度；使用：诊断和软预算；边界：空清单在请求中省略，不推断 Token 数。
func DefinitionBytes(defs []ToolDef) int {
	if len(defs) == 0 {
		return 0
	}
	raw, _ := json.Marshal(toolEnvelopes(defs))
	return len(raw)
}
