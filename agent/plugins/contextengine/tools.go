package contextengine

// 文件职责：发布私有前台工具与有界分页。使用：读取本轮投影与授权的导入知识。边界：不补查原始历史或远端。
import (
	h "DysonSphereBox/agent/harness"
	"bytes"
	"encoding/json"
	"github.com/google/uuid"
	"io"
	"slices"
	"strings"
	"unicode/utf8"
)

func decode(body []byte, out any) error {
	if !utf8.Valid(body) || len(body) > 8192 {
		return invalid
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	if d.Decode(out) != nil || d.Decode(new(any)) != io.EOF {
		return invalid
	}
	return nil
}

func (p *Plugin) tools(f map[string]bool) []h.Capability {
	var out []h.Capability
	add := func(name, label, description, schema string) {
		out = append(out, h.Capability{Name: name, ToolName: name, DisplayName: label, Description: description, Group: "context", GroupName: "会话上下文", Domain: "context", Kind: h.ContextMemory, ForegroundOnly: true, RequiresSession: true, ReadOnly: name != "context_manage", InputSchema: json.RawMessage(schema), Handler: p.invoke, Major: 1})
	}
	if f["localRecall"] {
		add("context_search", "搜索上下文", "仅在 complete=true、truncated=false 且用户未要求原文或显式读取时可直接引用短结果；不完整时按需 context_read。在已授权资料中检索，experience 包括用户导入或修订的知识。目录命中可用 load_tools 的 tools 指定单个可见 tool，下一批生效，技能正文走 read_game_skill；历史观察须重新核实。", `{"type":"object","additionalProperties":false,"properties":{"query":{"type":"string","minLength":1,"maxLength":256},"sources":{"type":"array","uniqueItems":true,"items":{"type":"string","enum":["memory","history","experience","skill","capability"]}},"limit":{"type":"integer","minimum":1,"maximum":10},"cursor":{"type":"string","maxLength":128}},"required":["query"]}`)
		add("context_read", "读取上下文", "用户要求原文、指定读取或缺页时使用。分页读取当前有效笔记或文本。仅作参考，不能作为审批、授权或实时回执。", `{"type":"object","additionalProperties":false,"properties":{"ref":{"type":"string","minLength":1,"maxLength":128},"offset":{"type":"integer","minimum":0}},"required":["ref"]}`)
	}
	if f["workingMemory"] && f["agentManage"] {
		add("context_manage", "整理私有笔记", "仅记录推断。remember/focus 需 content，update 需 ref 和 content，其他需 ref。整批提交，冲突请重新读取。", `{"type":"object","additionalProperties":false,"properties":{"baseRevision":{"type":"integer","minimum":0},"operations":{"type":"array","minItems":1,"maxItems":8,"items":{"type":"object","additionalProperties":false,"properties":{"action":{"type":"string","enum":["remember","update","focus","pin","unpin","release","archive"]},"ref":{"type":"string","maxLength":128},"content":{"type":"string","minLength":1,"maxLength":1024}},"required":["action"]}}},"required":["operations"]}`)
	}
	return out
}

// readRequest 职责：限定本地分页；边界：不允许任意文件定位。
type readRequest struct {
	Ref    string `json:"ref"`
	Offset int    `json:"offset"`
}
type searchRequest struct {
	Query   string   `json:"query"`
	Sources []string `json:"sources"`
	Limit   *int     `json:"limit"`
	Cursor  string   `json:"cursor"`
}

func (w *workspace) read(raw []byte) (any, error) {
	var q readRequest
	if decode(raw, &q) != nil || q.Ref == "" || len(q.Ref) > 128 || q.Offset < 0 {
		return nil, invalid
	}
	i, ok := w.refs[q.Ref]
	if idx := w.memory.find(q.Ref); idx >= 0 {
		i = w.memory.items[idx]
		ok = true
	}
	if !ok || i.Reader != "context_read" || !w.visible(i) {
		return nil, denied
	}
	if q.Offset > len(i.Text) || q.Offset < len(i.Text) && !utf8.RuneStart(i.Text[q.Offset]) {
		return nil, invalid
	}
	page := prefix(i.Text[q.Offset:], 4096)
	out := map[string]any{"ref": q.Ref, "revision": i.Revision, "content": page}
	if end := q.Offset + len(page); end < len(i.Text) {
		out["nextOffset"] = end
	}
	return out, nil
}

type pageLink struct {
	query string
	index int
	refs  []string
}

// parseSearch 职责：在触发本地查询前检查参数、来源授权与页长。
func (w *workspace) parseSearch(raw []byte) (searchRequest, int, map[string]bool, error) {
	var q searchRequest
	if decode(raw, &q) != nil || strings.TrimSpace(q.Query) == "" || strings.ContainsRune(q.Query, 0) || utf8.RuneCountInString(q.Query) > 256 || len(q.Cursor) > 128 {
		return q, 0, nil, invalid
	}
	n := 5
	if q.Limit != nil {
		n = *q.Limit
	}
	if n < 1 || n > 10 {
		return q, 0, nil, invalid
	}
	enabled := map[string]bool{"memory": w.options["workingMemory"], "history": w.options["historySearch"], "experience": w.options["experiences"] || w.options["longMemory"], "skill": w.options["skillSelection"], "capability": w.options["dynamicTools"]}
	for idx, src := range q.Sources {
		if !enabled[src] || slices.Contains(q.Sources[:idx], src) {
			return q, 0, nil, invalid
		}
	}

	return q, n, enabled, nil
}

// search 职责：无存储授权时仅搜索已有投影。
func (w *workspace) search(raw []byte) (any, error) {
	q, n, enabled, err := w.parseSearch(raw)
	if err != nil {
		return nil, err
	}
	return w.searchPage(q, n, enabled)
}

func (w *workspace) searchPage(q searchRequest, n int, enabled map[string]bool) (any, error) {
	key := stringID(q.Query, q.Sources)
	var snapshot []string
	start := 0
	if q.Cursor != "" {
		l, ok := w.pages[q.Cursor]
		if !ok || l.query != key {
			return nil, denied
		}
		start = l.index
		snapshot = l.refs
	}
	hits := []hit{}
	qtext := queryFor(q.Query)
	needle := qtext.needle
	add := func(i item) {
		if !w.visible(i) {
			return
		}
		if i.Kind == "knowledge" {
			i.Kind = "experience"
		}
		if !enabled[i.Kind] || len(q.Sources) > 0 && !slices.Contains(q.Sources, i.Kind) {
			return
		}
		m := qtext.match(i)
		if m.tier > 0 {
			hits = append(hits, m)
		}
	}
	if snapshot == nil {
		for _, i := range w.memory.items {
			add(i)
		}
		for _, i := range w.refs {
			add(i)
		}
		hits = distinct(hits)
		snapshot = make([]string, 0, min(len(hits), 640))
		for _, hit := range hits[:min(len(hits), 640)] {
			snapshot = append(snapshot, hit.i.Ref)
		}
	} else {
		for _, ref := range snapshot {
			i, ok := w.refs[ref]
			if k := w.memory.find(ref); k >= 0 {
				i = w.memory.items[k]
				ok = true
			}
			if !ok || !w.visible(i) {
				return nil, denied
			}
			if i.Kind == "knowledge" {
				i.Kind = "experience"
			}
			if !enabled[i.Kind] {
				return nil, denied
			}
			hits = append(hits, hit{i: i})
		}
		delete(w.pages, q.Cursor)
	}
	rows := []map[string]any{}
	out := map[string]any{"revision": w.memory.revision}
	for idx := start; idx < len(snapshot); idx++ {
		if len(rows) == n {
			if len(w.pages) >= 64 {
				return nil, limit
			}
			token := uuid.NewString()
			w.pages[token] = pageLink{key, idx, snapshot}
			out["nextCursor"] = token
			break
		}
		i := hits[idx].i
		summary := prefix(i.Text, 512)
		if len(i.Text) > 512 {
			summary = knowledgeSummary(i.Text, needle)
		}
		complete := summary == i.Text && i.Reader == "context_read" && i.Kind != "history" && i.Freshness != "snapshot"
		row := map[string]any{"ref": i.Ref, "kind": i.Kind, "summary": summary, "complete": complete, "truncated": summary != i.Text, "freshness": i.Freshness}
		if !complete {
			row["reader"] = i.Reader
		}
		if i.Kind == "capability" || i.Kind == "skill" {
			row["tool"] = w.toolName(i.Source)
		}
		rows = append(rows, row)
	}
	out["items"] = rows
	return out, nil
}
