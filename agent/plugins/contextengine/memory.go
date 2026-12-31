package contextengine

// 文件职责：管理单个前台角色的私有笔记。使用：授权快照内复制提交。边界：没有动作写入或授权参数。
import (
	h "DysonSphereBox/agent/harness"
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"slices"
	"strings"
	"unicode/utf8"
)

var (
	invalid = errors.New("INVALID_ARGUMENT")
	denied  = errors.New("NOT_AVAILABLE")
	limit   = errors.New("LIMIT")
)

// item 职责：保存不可变的单版本内容；使用：以随机引用寻址；边界：来源失效时随工作区清理。
type item struct {
	Ref, Kind, Text, Reader, Source, Freshness string
	Pinned, Archived, Protected                bool
	Revision                                   uint64
}

type operation struct {
	Action  string `json:"action"`
	Ref     string `json:"ref"`
	Content string `json:"content"`
}
type mutation struct {
	Base       *uint64     `json:"baseRevision"`
	Operations []operation `json:"operations"`
}
type outcome struct {
	Ref    string `json:"ref"`
	Status string `json:"status"`
}
type receipt struct {
	Revision uint64    `json:"revision"`
	Results  []outcome `json:"results"`
}
type replay struct {
	args   string
	result receipt
}

// memory 职责：维护有序引用和修改回执；边界：仅锁内替换，失败不更新。
type memory struct {
	revision uint64
	items    []item
	receipts map[string]replay
}

func (m *memory) find(ref string) int {
	return slices.IndexFunc(m.items, func(i item) bool { return i.Ref == ref })
}

// apply 职责：操作副本；使用：复用旧引用的操作只能指向原项；边界：宿主观察永远不可改写。
func (m *memory) apply(op operation) (outcome, error) {
	needsText := op.Action == "remember" || op.Action == "update" || op.Action == "focus"
	needsRef := op.Action != "remember" && op.Action != "focus"
	if needsRef != (op.Ref != "") || len(op.Ref) > 128 || needsText != (op.Content != "") || needsText && (strings.TrimSpace(op.Content) == "" || utf8.RuneCountInString(op.Content) > 1024) {
		return outcome{}, invalid
	}
	idx := m.find(op.Ref)
	if needsRef && idx < 0 {
		return outcome{}, denied
	}
	result := outcome{Ref: op.Ref, Status: "ok"}
	switch op.Action {
	case "remember", "focus", "update":
		next := item{Kind: "memory", Reader: "context_read", Freshness: "inference", Ref: uuid.NewString(), Text: op.Content, Revision: m.revision + 1}
		if op.Action == "focus" {
			next.Freshness = "focus"
			idx = slices.IndexFunc(m.items, func(i item) bool { return i.Freshness == "focus" })
		}
		if idx >= 0 {
			old := m.items[idx]
			if old.Protected || old.Kind != "memory" || old.Archived {
				return outcome{}, errors.New("PROTECTED")
			}
			next.Pinned = old.Pinned
			next.Source = old.Source
			m.items = slices.Delete(m.items, idx, idx+1)
		}
		m.items = append(m.items, next)
		result.Ref = next.Ref
	case "pin", "unpin":
		m.items[idx].Pinned = op.Action == "pin"
	case "release", "archive":
		i := m.items[idx]
		if i.Protected || i.Pinned || i.Kind != "memory" {
			return outcome{}, errors.New("PROTECTED")
		}
		if op.Action == "archive" {
			m.items[idx].Archived = true
		} else {
			m.items = slices.Delete(m.items, idx, idx+1)
		}
	default:
		return outcome{}, invalid
	}
	return result, nil
}

// fit 职责：先清理已归档项；边界：不逐出本批刚写入的项及固定项。
func (m *memory) fit() bool {
	size, pins := 0, 0
	for _, i := range m.items {
		size += len(i.Text)
		if i.Pinned {
			pins++
		}
	}
	if pins > 8 {
		return false
	}
	for len(m.items) > 64 || size > 256<<10 {
		idx := slices.IndexFunc(m.items, func(i item) bool { return !i.Pinned && i.Archived })
		if idx < 0 {
			idx = slices.IndexFunc(m.items, func(i item) bool {
				return !i.Pinned && !i.Protected && i.Revision <= m.revision && i.Freshness != "focus"
			})
		}
		if idx < 0 {
			return false
		}
		size -= len(m.items[idx].Text)
		m.items = slices.Delete(m.items, idx, idx+1)
	}
	return true
}

// manage 职责：整批校验、去重和一次替换；边界：调用号只在宿主工作区有效。
func (m *memory) manage(ctx context.Context, q h.InvokeRequest) (receipt, error) {
	var req mutation
	if len(q.Arguments) > 8192 || q.CallID == "" || decode(q.Arguments, &req) != nil || len(req.Operations) < 1 || len(req.Operations) > 8 {
		return receipt{}, invalid
	}
	id := stringID(q.Round, q.CallID)
	if prev, ok := m.receipts[id]; ok {
		if prev.args != string(q.Arguments) {
			return receipt{}, invalid
		}
		return prev.result, nil
	}
	if req.Base != nil && *req.Base != m.revision {
		return receipt{}, errors.New("REVISION_CONFLICT")
	}
	next := memory{revision: m.revision, items: slices.Clone(m.items)}
	res := receipt{Revision: m.revision + 1}
	for _, op := range req.Operations {
		if op.Ref != "" && m.find(op.Ref) < 0 {
			return receipt{}, denied
		}
		status, err := next.apply(op)
		if err != nil {
			return receipt{}, err
		}
		res.Results = append(res.Results, status)
	}
	if !next.fit() || len(m.receipts) >= 128 {
		return receipt{}, limit
	}
	if ctx.Err() != nil {
		return receipt{}, errors.New("TIMEOUT")
	}
	m.items = next.items
	m.revision = res.Revision
	if m.receipts == nil {
		m.receipts = map[string]replay{}
	}
	m.receipts[id] = replay{string(q.Arguments), res}
	return res, nil
}

// stringID 用结构化键隔离重复事件，不拼接外部标识。
func stringID(parts ...any) string { raw, _ := json.Marshal(parts); return string(raw) }

// prefix 以完整码点限制字节数。
func prefix(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
