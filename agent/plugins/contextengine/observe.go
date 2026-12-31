package contextengine

// 文件职责：观察完整批次并派生无原始参数的事件。使用：只采纳宿主终态。边界：动作结果以台账为准。
import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"

	"time"

	h "DysonSphereBox/agent/harness"
)

// restore 职责：只恢复宿主已复核的资料；使用：契约不匹配时跳过；边界：旧观察不成为现值。
func (w *workspace) restore(d Document) {
	if d.Body == "" || len(d.Body) > 8192 {
		return
	}
	source := d.Kind
	switch d.Kind {
	case "memory":
		if !w.options["workingMemory"] || !w.options["longMemory"] {
			return
		}
		// 快照存的是若干条独立笔记，不把数组连同重复材料作为一个命中。
		var texts []string
		if json.Unmarshal([]byte(d.Body), &texts) != nil || len(texts) > 64 {
			return
		}
		for _, text := range texts {
			if text == "" {
				continue
			}
			note := d
			note.Body = text
			w.restoreReference(note, "memory")
		}
		return
	case "checkpoint":
		source = "memory"
		if !w.options["checkpoints"] || !w.options["workingMemory"] {
			return
		}
	case "knowledge":
		if !w.options["longMemory"] {
			return
		}
		source = "experience"
	case "experience":
		if !w.options["experiences"] {
			return
		}
	case "stat":
		if w.options["passiveLearning"] {
			for _, c := range w.catalog {
				if c.Fingerprint == d.Fingerprint {
					var stat measurement
					if json.Unmarshal([]byte(d.Body), &stat) == nil && stat.Used > 0 {
						w.totals[c.ID] = stat
						w.counts[c.ID] = max(0, min(20, stat.Verified-stat.Failed))
					}
				}
			}
		}
		return
	default:
		return
	}
	w.restoreReference(d, source)
}

// restoreReference 职责：为受权正文分段签发独立引用；边界：不拆分或修改原始工具调用。
func (w *workspace) restoreReference(d Document, source string) {
	ref := w.offer(source, d.Body, "context_read", d.ID)
	i := w.refs[ref]
	i.Revision = d.Version
	i.Freshness = "historical"
	w.refs[ref] = i
	w.documents[ref] = d
}

type measurement struct {
	Loaded   int `json:"loaded"`
	Used     int `json:"used"`
	Failed   int `json:"failed"`
	Verified int `json:"verified"`
}

// observe 职责：批次去重、失败恢复识别和阶段检查点；边界：派生入队失败不抹除原聊天。
func (p *Plugin) observe(ctx context.Context, b h.ContextBatch) {
	if ctx.Err() != nil || b.Version != 1 || !p.deps.Valid(b.Scope) {
		return
	}
	_, version := p.deps.Settings(b.Scope.UserID)
	p.mu.Lock()
	w := p.space
	if !w.matches(b.Scope, b.Revision, version) {
		p.mu.Unlock()
		return
	}
	rows := w.settle(b)
	p.mu.Unlock()
	if b.Scope.UserID == "local" || b.Scope.UserID == "" || p.deps.Persist == nil {
		return
	}
	for _, r := range rows {
		if ctx.Err() != nil {
			return
		}
		if p.deps.Persist(b.Scope, b.Revision, r) && r.Kind == "sample" && p.deps.Sample != nil {
			p.deps.Sample(r.ID)
		}
	}
}

func (w *workspace) settle(b h.ContextBatch) []Derived {
	out := []Derived{}
	stats := map[string]measurement{}
	if w.options["passiveLearning"] {
		for _, id := range w.loaded {
			stats[id] = measurement{Loaded: 1}
		}
	}
	key := func(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(stringID(w.scope, s)))) }
	serial := uint64(time.Now().UnixNano())
	for _, r := range b.Results {
		if r.Reused || r.CallID == "" {
			continue
		}
		event := stringID(b.Round, r.CallID)
		if w.seen[event] || len(w.seen) >= 1024 {
			continue
		}
		w.seen[event] = true
		idx := slices.IndexFunc(w.catalog, func(c h.ContextCandidate) bool { return c.ID == r.Capability || c.ToolName == r.Capability })
		if idx < 0 {
			continue
		}
		c := w.catalog[idx]
		if c.Kind == h.ContextMemory {
			continue
		}
		if r.Status == "pending" || r.Status == "partial" || r.Status == "unknown" {
			w.outcomes[c.ID] = "待核实，仅查原始台账"
		}
		if r.Status != "failed" && r.Status != "success" {
			continue
		}
		w.trace(c, r)
		if r.Status == "failed" && w.options["experiences"] {
			// 已召回经验遇到同契约失败时先暂停，修订只产生新候选。
			for ref, d := range w.documents {
				if d.Kind != "experience" || d.Fingerprint == "" || d.Fingerprint != c.Fingerprint {
					continue
				}
				delete(w.documents, ref)
				delete(w.refs, ref)
				out = append(out, Derived{ID: key("counter:" + event), Kind: "sample", Source: "counter", Body: w.counter(c), Fingerprint: c.Fingerprint, Revision: serial})
			}
		}
		m := stats[c.ID]
		m.Used++
		if r.Status == "failed" {
			w.failures[c.ID]++
			m.Failed++
		}
		if r.Success && r.Status == "success" {
			m.Verified++
			w.outcomes[c.ID] = "已收到成功终态，非当前现场值"
			if w.options["passiveLearning"] {
				w.counts[c.ID] = min(20, w.counts[c.ID]+1)
			}
			if w.options["experiences"] && w.failures[c.ID] >= 2 && c.Fingerprint != "" {
				// 固定事件字典，仅传本地别名，拒绝任意回执文本流向独立模型。
				out = append(out, Derived{ID: key("recovery:" + c.Fingerprint), Kind: "sample", Source: "recovery", Fingerprint: c.Fingerprint, Body: w.sample(c), Revision: serial})
			}
			delete(w.failures, c.ID)
		}
		stats[c.ID] = m
	}
	out = append(out, w.derivedStats(b, stats, serial)...)
	out = append(out, w.snapshots(b, serial)...)
	return out
}

func (w *workspace) toolName(id string) string {
	for _, c := range w.catalog {
		if c.ID == id {
			return c.ToolName
		}
	}
	return ""
}
