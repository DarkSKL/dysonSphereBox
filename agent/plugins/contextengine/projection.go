package contextengine

// 文件职责：合并当前目标下的受权笔记、资料及候选，约束提示增量。
// 使用：目录选择和快照复核完成后。边界：不改写消息正文、工具声明、当前请求依赖或原始台账。
import (
	h "DysonSphereBox/agent/harness"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"
)

// contextIntent 职责：提取声明中的显式入口；使用：只比对目录名和引用，不从业务名推断权限或用户语言。
func (w *workspace) contextIntent(in h.ContextInput) bool {
	words := identifierSet(in.Objective)
	for _, candidate := range w.catalog {
		if words[strings.ToLower(candidate.ToolName)] || words[strings.ToLower(candidate.ID)] {
			return true
		}
	}
	if mentions(in.Objective, "load_tools") {
		return true
	}
	for _, ref := range w.memory.items {
		if ref.Ref != "" && strings.Contains(in.Objective, ref.Ref) {
			return true
		}
	}
	return false
}

// requestedByName 职责：只识别当前授权目录中的工具名；边界：不把声明片段或隐藏名称发到提示词。
func mentions(text, name string) bool {
	if name == "" || !strings.Contains(strings.ToLower(text), strings.ToLower(name)) {
		return false
	}
	return identifierSet(text)[strings.ToLower(name)]
}

// identifierSet 职责：生成完整标识符集；使用：对目录多次匹配共享查询词表；边界：点号与分隔符不产生部分名称授权。
func identifierSet(text string) map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.FieldsFunc(text, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.')
	}) {
		if word != "" {
			set[strings.ToLower(word)] = true
		}
	}
	return set
}

// referenced 职责：检查当前请求组中的实时结果和历史副本；边界：文本命中只用于减少重复，绝不据此确认业务成功。
func referenced(in h.ContextInput, i item) bool {
	raw, _ := json.Marshal(i.Text)
	quoted := string(raw[1 : len(raw)-1])
	if strings.TrimSpace(in.Objective) == strings.TrimSpace(i.Text) {
		return true
	}
	for _, b := range in.Blocks {
		if b.GroupID == "" || b.GroupID != in.Scope.GroupID {
			continue
		}
		if b.Kind == "exchange" && len(b.Dependencies) > 0 {
			if strings.Contains(b.Text, i.Ref) || strings.Contains(b.Text, quoted) || strings.Contains(b.Text, i.Text) {
				return true
			}
		}
	}
	return false
}

// project 职责：只在来源唯一且文本可完整传达时自动召回普通笔记；使用：显式请求及接续调用以工具回执为准；边界：推断不是实时观察。
func (w *workspace) project(in h.ContextInput, plan *h.ContextPlan, budget int) bool {
	if w.contextIntent(in) {
		return false
	}
	send := func(i item, kind string) bool {
		if !w.canProject(i) || i.Text == "" || len(plan.Evidence) >= 20 || referenced(in, i) {
			return false
		}
		note := kind == "note"
		text := i.Text
		if note {
			if len(text) > 1024 {
				return false
			}
			text = "完整历史笔记（推断）。未指定读取或原文时可直接引用，明确的工具请求优先：\n" + text
		} else {
			if kind == "checkpoint" {
				text = "历史阶段线索，仅用于核对；不得自动继续操作或替代原始台账。\n" + text
			}
			text = prefix(text, 720)
		}
		e := h.ContextEvidence{Ref: i.Ref, Kind: kind, Text: text, Sources: []string{i.Ref}}
		cost := evidenceBytes(e)
		if cost > budget {
			return false
		}
		plan.Evidence = append(plan.Evidence, e)
		budget -= cost
		return true
	}
	q := queryFor(in.Objective)
	if i, ok := w.nearestNote(q); ok {
		// 资料已在当前组工具回复时也不再附加目录或历史推断。
		if referenced(in, i) {
			return true
		}
		return send(i, "note")
	}
	if q.needle == "" || !w.options["localRecall"] && !w.options["checkpoints"] {
		return false
	}
	// 约束线索与经验按相关性而非引用随机顺序加载；候选和明示笔记不叠加。
	var ranked []hit
	for _, d := range w.refs {
		if d.Kind == "memory" && d.Freshness == "inference" {
			continue
		}
		src, ok := w.documents[d.Ref]
		if !ok || src.Kind == "memory" {
			continue
		}
		if src.Kind == "checkpoint" {
			// 只作关联的阶段恢复；检索笔记和控制目标不会把检查点当成用户观察。
			if !w.canProject(d) || q.needle == "" || utf8.RuneCountInString(q.needle) < 2 {
				continue
			}
			line, _, _ := strings.Cut(d.Text, "\n")
			if _, goal, ok := strings.Cut(line, "："); ok && strings.TrimSpace(goal) != "" {
				line = goal
			}
			matched := strings.Contains(strings.ToLower(line), q.needle) || strongOverlap(in.Objective, line)
			if !matched {
				continue
			}
		} else if !w.options["localRecall"] || !w.visible(d) {
			continue
		}
		m := q.match(d)
		if m.tier >= 2 || m.overlap >= 3 || src.Kind == "checkpoint" {
			ranked = append(ranked, m)
		}
	}
	for _, m := range distinct(ranked) {
		if send(m.i, w.documents[m.i.Ref].Kind) {
			break
		}
	}
	return false
}

// evidenceBytes 职责：按 JSON 实际转义核算动态来源；边界：只作选择器软预算，宿主最终协议量为准。
func evidenceBytes(e h.ContextEvidence) int {
	bytes, err := json.Marshal(e)
	if err != nil {
		return int(^uint(0) >> 1)
	}
	return len(bytes) + 1
}

// coverBudget 职责：按信号优先级合并有界证据；边界：超限整项跳过，不截断请求参数或 JSON。
func coverBudget(plan *h.ContextPlan, budget int) {
	if len(plan.Evidence) == 0 {
		return
	}
	seen := map[string]bool{}
	plan.Evidence = slices.DeleteFunc(plan.Evidence, func(e h.ContextEvidence) bool {
		key := e.Ref
		if seen[key] {
			return true
		}
		size := evidenceBytes(e)
		if size > budget {
			return true
		}
		budget -= size
		seen[key] = true
		return false
	})
}

// canProject 职责：阶段恢复单独校验；使用：只允许没有真实活动笔记的同工作区使用检查点；边界：不把检查点或归档目标暴露给普通笔记搜索。
func (w *workspace) canProject(i item) bool {
	doc, ok := w.documents[i.Ref]
	if !ok || doc.Kind != "checkpoint" {
		return w.visible(i)
	}
	if i.Archived || i.Source != doc.ID || i.Revision != doc.Version || !w.options["checkpoints"] || !w.options["workingMemory"] {
		return false
	}
	for _, m := range w.memory.items {
		if !m.Protected && m.Kind == "memory" && w.visible(m) {
			return false
		}
	}
	for ref, doc := range w.documents {
		if doc.Kind == "memory" && w.visible(w.refs[ref]) {
			return false
		}
	}
	return true
}
