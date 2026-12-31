package agent

// 文件职责：增量公开单项加载，原协议继续适用于基础请求。
// 使用：选择后核权、回放和执行回执。边界：不向模型传全量别名枚举，不注册额外工具。

import (
	"DysonSphereBox/agent/llm"
	"bytes"
	"encoding/json"
	"io"
	"slices"
	"strings"
)

// loadReceipt 职责：确认下批选集；使用：宿主回放；边界：必须与申请列表一致。
type loadReceipt struct {
	groupSelection
	Loaded bool   `json:"loaded"`
	Next   string `json:"next"`
}

// dynamicLoader 职责：描述互斥操作；使用：仅动态轮；边界：工具别名在函数内部复核，目录只发组名。
func dynamicLoader(groups []string) llm.ToolDef {
	list := func(items map[string]any) map[string]any {
		return map[string]any{"type": "array", "uniqueItems": true, "minItems": 1, "items": items}
	}
	schema := map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{
		"groups": list(map[string]any{"type": "string", "enum": groups}),
		"tools":  list(map[string]any{"type": "string", "maxLength": 128}),
	}}
	args, _ := json.Marshal(schema)
	return llm.ToolDef{Name: "load_tools", Description: "groups 按组或 tools 按已知精确工具别名加载，严格二选一。下一批生效，替换上次选择。本轮可用项以工具列表为准。", Parameters: args}
}

// parseToolSelection 职责：精确校验单键；使用：加载器和历史；边界：拒绝混合、空值、多次同键和尾随内容。
func parseToolSelection(raw []byte, allowTools bool) (groupSelection, bool) {
	var out groupSelection
	d := json.NewDecoder(bytes.NewReader(raw))
	if v, e := d.Token(); e != nil || v != json.Delim('{') {
		return out, false
	}
	k, e := d.Token()
	if e != nil || k != "groups" && (!allowTools || k != "tools") {
		return out, false
	}
	var names []string
	if d.Decode(&names) != nil || len(names) == 0 || d.More() {
		return out, false
	}
	if v, err := d.Token(); err != nil || v != json.Delim('}') {
		return out, false
	}
	if _, err := d.Token(); err != io.EOF {
		return out, false
	}
	seen := map[string]bool{}
	for _, n := range names {
		if n == "" || seen[n] || strings.TrimSpace(n) != n {
			return out, false
		}
		seen[n] = true
	}
	if k == "tools" {
		out.Tools = names
	} else {
		out.Groups = names
	}
	return out, true
}

// permitted 职责：逐项比对本轮授权工具；使用：显式工作集确认；边界：不能按前缀回退、自动扩组或加载虚拟路由。
func (c toolCatalog) permitted(sel groupSelection) bool {
	if len(sel.Tools) > 0 && !c.enhanced {
		return false
	}
	for _, name := range sel.Tools {
		if len(name) > 128 || !slices.ContainsFunc(c.all, func(d llm.ToolDef) bool { return d.Name == name }) {
			return false
		}
	}
	for _, group := range sel.Groups {
		if !c.enhanced && group == "encyclopedia" || !slices.ContainsFunc(c.all, func(d llm.ToolDef) bool { return d.Group == group && d.Name != "read_game_skill" }) {
			return false
		}
	}
	return true
}

// validSingleLoad 职责：校验单项申请和真实应答；使用：完整消息组内调用；边界：旧模式、错误、别名失效、改写或缺少授权时不回放。
func (a historyAccess) validSingleLoad(call ToolCallInfo, result ChatMessage) (bool, bool) {
	var request, reply map[string]json.RawMessage
	if json.Unmarshal([]byte(call.Arguments), &request) != nil {
		return false, true
	}
	_ = json.Unmarshal([]byte(result.Content), &reply)
	if request["tools"] == nil && reply["tools"] == nil {
		return false, false
	}
	selection, ok := parseToolSelection([]byte(call.Arguments), true)
	if !ok || !a.dynamic || result.IsError || len(selection.Tools) == 0 || reply["groups"] != nil {
		return false, true
	}
	var receipt loadReceipt
	if json.Unmarshal([]byte(result.Content), &receipt) != nil || !receipt.Loaded || !slices.Equal(receipt.Tools, selection.Tools) {
		return false, true
	}
	for _, name := range selection.Tools {
		if !a.tools[name] || a.memory[name] {
			return false, true
		}
	}
	return true, true
}
