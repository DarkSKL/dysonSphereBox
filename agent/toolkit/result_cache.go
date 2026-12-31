package toolkit

// 文件职责：运行内结果分页及大小限制。宿主提供身份与权限复核，缓存无业务执行入口。
import (
	"context"
	"encoding/json"
	"slices"
	"time"
)

const ResultReader = "read_tool_result"

type runReceipt struct {
	tool, id, raw string
	failed        bool
	expires       time.Time
}

type ResultCache struct {
	entries []runReceipt
	offered bool
}

// Offer 仅标记有已授权来源的页面，名称冲突由宿主在组装模型目录时处理。
func (r *ResultCache) Offer(visible func(string) bool) bool {
	now := time.Now()
	r.entries = slices.DeleteFunc(r.entries, func(item runReceipt) bool { return !now.Before(item.expires) })
	r.offered = slices.ContainsFunc(r.entries, func(item runReceipt) bool { return visible(item.tool) })
	return r.offered
}

func (r *ResultCache) Read(ctx context.Context, args json.RawMessage, valid func(string) bool) (string, bool, error) {
	var input struct {
		Tool   string `json:"tool"`
		ID     string `json:"sourceCallId"`
		Offset int    `json:"offset"`
	}
	const denied = `{"error":"本轮没有可读的对应结果或偏移无效"}`
	if !r.offered || !json.Valid(args) || Decode(args, &input) != nil || input.Tool == ResultReader || ctx.Err() != nil {
		return denied, true, nil
	}
	for _, item := range r.entries {
		if item.id != input.ID || item.tool != input.Tool || !time.Now().Before(item.expires) {
			continue
		}

		if !valid(item.tool) {
			break
		}
		page, ok := ResultPage(item.raw, item.tool, item.id, input.Offset, item.failed)
		if ok && ctx.Err() == nil && valid(item.tool) {
			return page, false, nil
		}
		break
	}
	return denied, true, nil
}

// bound 先归纳再缓存，单项上限 4 MiB，总计 8 MiB，按先进先出淘汰。
func (r *ResultCache) Bound(raw, name, id, status string, failed bool, valid func(string) bool) string {
	return r.BoundWithLimit(raw, name, id, status, failed, 6144, valid)
}

// BoundWithLimit 仅对调用者选择的模型预算分页。宿主决定不同通道的原始展示策略。
func (r *ResultCache) BoundWithLimit(raw, name, id, status string, failed bool, limit int, valid func(string) bool) string {
	if limit < 2048 {
		limit = 2048
	}
	if name == ResultReader || name == "load_tools" || name == "read_game_skill" {
		limit = 32 << 10
	}
	if len(raw) <= limit {
		return raw
	}
	reply := map[string]any{"truncated": true, "status": status, "totalBytes": len(raw), "summary": ResultSummary(raw, limit-1024)}
	if name != ResultReader && name != "load_tools" && id != "" && len(id) <= 256 && len(name) <= 128 && len(raw) <= 4<<20 && valid(name) {
		r.entries = slices.DeleteFunc(r.entries, func(old runReceipt) bool { return old.id == id })
		r.entries = append(r.entries, runReceipt{tool: name, id: id, raw: raw, failed: failed, expires: time.Now().Add(5 * time.Minute)})
		size := 0
		for i := len(r.entries) - 1; i >= 0; i-- {
			size += len(r.entries[i].raw)
			if size > 8<<20 || len(r.entries)-i > 8 {
				r.entries = slices.Delete(r.entries, 0, i+1)
				break
			}
		}
		reply["read"] = map[string]any{"tool": name, "sourceCallId": id, "offset": 0}
		reply["reader"] = ResultReader
	} else {
		reply["readable"] = false
	}
	encoded := ResultJSON(reply)
	if len(encoded) > limit {
		reply["summary"] = ResultSummary(raw, 2048)
		return ResultJSON(reply)
	}
	return encoded
}
