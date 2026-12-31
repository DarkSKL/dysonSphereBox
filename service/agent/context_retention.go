package agent

// 文件职责：按授权后的完整原始批签发跨目标淘汰权限。使用：仅增强历史选择。
// 边界：可移出工作集不等于可重用，更不表示现场仍有效；禁止从显示名或自然语言猜测。

import (
	"DysonSphereBox/agent/harness"
	"encoding/json"
	"strings"
)

// retirable 职责：逐项验证授权、原始终态和批次完整性；使用：exchange 复核后；边界：混合写、异步或有依赖的批次全部保留。
func (p *turnProjection) retirable(m ChatMessage, results []ChatMessage) bool {
	if m.GroupID == "" || len(m.ToolCalls) == 0 || len(results) != len(m.ToolCalls) || m.IsError || m.TaskID != "" {
		return false
	}
	byID := map[string]ChatMessage{}
	for _, r := range results {
		if r.Role != "tool" || r.IsError || r.TaskID != "" || r.GroupID != m.GroupID || r.ToolCallID == "" || r.Status != "done" || !completeObservation(r.Content) {
			return false
		}
		if _, seen := byID[r.ToolCallID]; seen {
			return false
		}
		byID[r.ToolCallID] = r
	}
	for _, call := range m.ToolCalls {
		r, ok := byID[call.ID]
		if !ok || r.ToolName != call.Name {
			return false
		}
		delete(byID, call.ID)
		if call.Name == "load_tools" {
			var receipt struct {
				Loaded        bool
				Groups, Tools []string
			}
			if json.Unmarshal([]byte(r.Content), &receipt) != nil || !receipt.Loaded || len(receipt.Groups)+len(receipt.Tools) == 0 {
				return false
			}
			continue
		}
		if call.Name == resultReader {
			return false
		}
		c, ok := p.byAlias[call.Name]
		if !ok || !c.ReadOnly || c.Destructive || c.ForegroundOnly || c.Kind != harness.BoxRead && c.Kind != harness.GameQuery || c.CatalogCurrent != nil && !c.CatalogCurrent() {
			return false
		}
	}
	return len(byID) == 0
}

// completeObservation 职责：过滤未决和不完整视图；使用：单项终态检查；边界：只看结构化协议位，不解析玩家文本或业务名称。
func completeObservation(raw string) bool {
	if len(raw) == 0 || len(raw) > 1<<20 || !json.Valid([]byte(raw)) {
		return false
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &obj) != nil {
		return false
	}
	return closedEnvelope(obj, 0)
}

// closedEnvelope 职责：区分完整页面与尚有后续的来源；使用：受控嵌套结果；边界：未知状态、截断和未核验标志拒绝。
func closedEnvelope(obj map[string]json.RawMessage, depth int) bool {
	if obj == nil || depth > 4 {
		return false
	}
	for key, field := range obj {
		switch strings.ToLower(key) {
		case "status":
			var status string
			if json.Unmarshal(field, &status) != nil {
				return false
			}
			switch status {
			case "ok", "success", "done", "completed":
			default:
				return false
			}
		case "incomplete", "truncated", "pending", "hasmore", "hasnext", "hasnextpage", "partial", "reused":
			if string(field) != "false" {
				return false
			}
		case "complete", "success", "ok":
			if string(field) != "true" {
				return false
			}
		case "sourcecallid", "nextcursor", "nextpage", "nextoffset", "nexttoken", "approval", "operationid", "taskid", "error":
			if string(field) != "null" && string(field) != `""` {
				return false
			}
		case "data", "result", "page", "pagination", "meta":
			var child map[string]json.RawMessage
			if len(field) > 0 && field[0] == '{' && (json.Unmarshal(field, &child) != nil || !closedEnvelope(child, depth+1)) {
				return false
			}
		}
	}
	return true
}
