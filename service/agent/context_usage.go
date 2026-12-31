package agent

// 文件职责：将单次请求实测数据关联到已结算轮。使用：序列化前及 Handle 后。
// 边界：未知用量留空，仅收集已声明字段名，不保存参数值或错误详情。

import (
	"DysonSphereBox/agent/harness"
	"DysonSphereBox/agent/llm"
	"encoding/json"
	"slices"
)

// sameCatalog 职责：复用已有文档与 Schema 投影；使用：同组同目录版本；边界：逐项核对可见集合。
func (p *turnProjection) sameCatalog(v harness.View) bool {
	n := 0
	for _, c := range v.Capabilities {
		if !v.Enabled[c.Name] || !v.Exposed(c) || c.Hidden {
			continue
		}
		if _, ok := p.candidates[c.Name]; !ok {
			return false
		}
		n++
	}
	return n == len(p.candidates)
}

// observedFields 职责：交集投影；使用：测量字段命中；边界：拒绝额外字段和非对象。
func observedFields(fields []string, raw json.RawMessage) []string {
	var args map[string]json.RawMessage
	if len(fields) == 0 || len(raw) > 1<<20 || json.Unmarshal(raw, &args) != nil {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(fields), func(name string) bool { return args[name] == nil })
}

// recordSize 职责：分项记录最终投影；使用：补齐推理字段之后；边界：仅增强时计量。
func (t *contextTurn) recordSize(messages []llm.Message, tools []llm.ToolDef) {
	if !t.enhanced {
		return
	}
	b := &t.usage
	// 与供应商数组编码相同的括号和逗号分配到其他项，推理仅统计该字段实际增量。
	b.OtherBytes = 2 + max(0, len(messages)-1)
	for index, m := range messages {
		raw, err := json.Marshal(m)
		if err != nil {
			continue
		}
		n := len(raw)
		if m.ReasoningContent != "" {
			m.ReasoningContent = ""
			without, _ := json.Marshal(m)
			b.ReasoningBytes += n - len(without)
			n = len(without)
		}
		switch {
		case m.Role == "system":
			b.PromptBytes += n
		case index == t.evidenceIndex && index > 0:
			b.EvidenceBytes += n
		case m.Role == "user":
			b.UserBytes += n
		case m.Role == "tool" || len(m.ToolCalls) > 0:
			b.ExchangeBytes += n
		default:
			b.OtherBytes += n
		}
	}
	b.HistoryBytes = b.PromptBytes + b.EvidenceBytes + b.ReasoningBytes + b.UserBytes + b.ExchangeBytes + b.OtherBytes
	b.ToolBytes = llm.DefinitionBytes(tools)
	for _, def := range tools {
		if t.directory != nil {
			if _, found := t.directory.byAlias[def.Name]; found {
				b.Selected++
			}
		}
	}
}

// recordTrace 职责：复制本次响应数据；使用：含失败调用；边界：只接受固定错误分类。
func (t *contextTurn) recordTrace(trace llm.TraceEvent, err error) {
	if !t.enhanced {
		return
	}
	b := &t.usage
	b.Input, b.Output, b.Cached = trace.Usage.Input, trace.Usage.Output, trace.Usage.Cached
	b.RequestBytes = trace.RequestBytes
	b.LatencyMs = trace.DurationMs
	if err != nil {
		switch {
		case trace.HTTPStatus == 0:
			b.ErrorClass = "transport"
		case trace.HTTPStatus < 200 || trace.HTTPStatus >= 300:
			b.ErrorClass = "provider"
		default:
			b.ErrorClass = "protocol"
		}
	}
}
