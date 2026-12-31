package contextengine

// 文件职责：把终态、声明和请求用量变成有界派生资料。使用：每批在工作区副本内处理。边界：样本只输出类别、局部别名和事件。
import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	h "DysonSphereBox/agent/harness"
)

type shape struct {
	Result string   `json:"result"`
	Fields []string `json:"fields"`
}

// trace 职责：只处理已声明字段；使用：别名由契约顺序决定；边界：不保存实参及供应商错误。
func (w *workspace) trace(c h.ContextCandidate, r h.ContextResult) {
	fields := []string{}
	for n, k := range c.Fields {
		if n >= 24 {
			break
		}
		if slices.Contains(r.Fields, k) {
			fields = append(fields, "field_"+string(rune('A'+n)))
		}
	}
	row := shape{Result: r.Status, Fields: fields}
	seq := w.evidence[c.ID]
	if len(seq) >= 3 {
		seq = slices.Clone(seq[len(seq)-2:])
	}
	w.evidence[c.ID] = append(seq, row)
	if r.Status == "failed" {
		w.outcomes[c.ID] = "上次执行失败，需复查"
	}
}

func (w *workspace) sample(c h.ContextCandidate) string {
	category := "extension"
	switch c.Kind {
	case h.BoxRead:
		category = "local_read"
	case h.BoxWrite:
		category = "local_change"
	case h.GameQuery:
		category = "scene_read"
	case h.GameAction:
		category = "scene_action"
	case h.GameStream:
		category = "stream"
	}
	seq := w.evidence[c.ID]
	shapeChange := "unknown"
	if len(seq) > 1 {
		shapeChange = "same_declared_fields"
		if !slices.Equal(seq[0].Fields, seq[len(seq)-1].Fields) {
			shapeChange = "different_declared_fields"
		}
	}
	body, _ := json.Marshal(map[string]any{"event": "recovery", "category": category, "field_pattern": shapeChange, "events": seq, "evidence": []string{"failure", "retry", "success"}})
	return string(body)
}

func (w *workspace) stable(kind string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(stringID(w.scope.UserID, w.scope.SessionID, w.scope.Role, w.scope.InstanceID, kind))))
}

func (w *workspace) derivedStats(b h.ContextBatch, stats map[string]measurement, serial uint64) []Derived {
	if w.statsSeen[b.Round] {
		return nil
	}
	w.statsSeen[b.Round] = true
	result := []Derived{}
	if w.options["diagnostics"] {
		report := map[string]any{"轮次": b.Round, "请求字节": b.RequestBytes, "候选": b.Candidates, "已选": b.Selected, "淘汰": max(0, b.Candidates-b.Selected), "历史字节": b.HistoryBytes, "工具字节": b.ToolBytes, "输入": b.Input, "缓存": b.Cached, "输出": b.Output, "耗时毫秒": b.LatencyMs, "选择毫秒": b.SelectionMs, "失败类别": b.ErrorClass,
			"提示字节": b.PromptBytes, "证据字节": b.EvidenceBytes, "推理字节": b.ReasoningBytes, "用户字节": b.UserBytes, "交互字节": b.ExchangeBytes, "其他字节": b.OtherBytes,
		}
		raw, _ := json.Marshal(report)
		result = append(result, Derived{ID: w.stable(fmt.Sprintf("diagnostic:%d", b.Round%16)), Kind: "diagnostic", Body: string(raw), Source: "engine", Revision: serial})
	}
	if !w.options["passiveLearning"] {
		return result
	}
	for _, c := range w.catalog {
		stat, ok := stats[c.ID]
		if !ok || c.Kind == h.ContextMemory || c.Fingerprint == "" || stat.Used == 0 && w.totals[c.ID].Used == 0 {
			continue
		}
		v := w.totals[c.ID]
		if v.Loaded > 5000 || v.Used > 5000 {
			v = measurement{Loaded: v.Loaded / 2, Used: v.Used / 2, Failed: v.Failed / 2, Verified: v.Verified / 2}
		}
		v.Loaded += stat.Loaded
		v.Used += stat.Used
		v.Failed += stat.Failed
		v.Verified += stat.Verified
		w.totals[c.ID] = v
		body, _ := json.Marshal(v)
		result = append(result, Derived{ID: w.stable("stat:" + c.Fingerprint), Kind: "stat", Source: "engine", Body: string(body), Fingerprint: c.Fingerprint, Revision: serial})
		if len(result) >= 36 {
			break
		}
	}
	return result
}

// annotate 职责：更新当前授权目标和历史线索；使用：只取目标原句；边界：不造计划、不覆盖用户的关注点。
func (w *workspace) annotate(in h.ContextInput) {
	if !w.options["workingMemory"] || !w.options["autoManage"] {
		w.goal = ""
		return
	}
	w.goal = prefix(strings.TrimSpace(in.Objective), 512)
	if w.goal == "" {
		return
	}
	// 目标只存在于权威用户块和阶段检查点，禁止占用笔记容量或推进笔记版本。
	// 恢复时，仅移出宿主标记的控制副本。人工记录保持到明确整理。
	for n, i := range w.memory.items {
		if i.Freshness == "objective" {
			w.memory.items[n].Archived = true
		}
	}
}

// snapshots 职责：输出推断笔记、受核验成功和待查询定位；边界：永不恢复动作或私有推理。
func (w *workspace) snapshots(b h.ContextBatch, serial uint64) []Derived {
	if !w.options["workingMemory"] {
		return nil
	}
	out := []Derived{}
	var notes []string
	for _, i := range w.memory.items {
		if i.Archived || i.Protected || i.Freshness == "objective" {
			continue
		}
		if i.Pinned || i.Freshness == "focus" || len(notes) < 2 {
			notes = append(notes, prefix(i.Text, 384))
		}
	}
	if len(notes) > 0 && w.options["longMemory"] && w.memory.revision > 0 && uint64(w.published) != w.memory.revision {
		raw, _ := json.Marshal(notes)
		for len(raw) > 8192 && len(notes) > 1 {
			notes = notes[:len(notes)-1]
			raw, _ = json.Marshal(notes)
		}
		out = append(out, Derived{ID: w.stable("memory"), Source: "inference", Kind: "memory", Body: string(raw), Revision: serial})
		w.published = int(w.memory.revision)
	}
	if !w.options["checkpoints"] || !b.Terminal && b.Round < 12 && len(w.memory.items) < 48 && len(b.Results) == 0 {
		return out
	}
	lines := []string{"历史目标，仅供核实：" + w.goal}
	if len(notes) > 0 {
		lines = append(lines, "历史推断："+strings.Join(notes, "；"))
	}
	keys := sortedKeys(w.outcomes)
	sort.Strings(keys)
	for _, name := range keys {
		if len(lines) >= 9 {
			break
		}
		for _, c := range w.catalog {
			if c.ID == name && c.Fingerprint != "" {
				lines = append(lines, fmt.Sprintf("历史事件 %d：%s", len(lines), w.outcomes[name]))
				break
			}
		}
	}
	if len(lines) == 1 && w.goal == "" {
		return out
	}
	text := prefix(strings.Join(lines, "\n"), 4096)
	if text != w.last {
		w.last = text
		out = append(out, Derived{ID: w.stable(stringID("checkpoint", w.rev.PlanEpoch)), Source: "inference", Kind: "checkpoint", Body: text, Revision: serial})
	}
	return out
}

// counter 职责：构造不含失败实参的对照；边界：模型只看到字段别名，来源映射由库维护。
func (w *workspace) counter(c h.ContextCandidate) string {
	var report map[string]any
	if json.Unmarshal([]byte(w.sample(c)), &report) != nil {
		return ""
	}
	report["event"] = "counter"
	report["evidence"] = []string{"failure", "success"}
	report["events"] = []any{map[string]string{"result": "previously_confirmed"}, w.evidence[c.ID][len(w.evidence[c.ID])-1]}
	body, _ := json.Marshal(report)
	return string(body)
}
