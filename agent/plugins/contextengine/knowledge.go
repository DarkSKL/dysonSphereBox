package contextengine

// 文件职责：主动搜索时补查用户导入或修订的知识。仅在本工作区保留少量回读凭据，不扩充自动组装的文档清单。
import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	h "DysonSphereBox/agent/harness"
)

// searchContext 职责：先在锁内核实参数，锁外查库，返回后再次核实所在工作区和授权代次。
// 边界：分页只读取原快照，数据库超时不消耗热集搜索的全部时间。
func (p *Plugin) searchContext(ctx context.Context, req h.InvokeRequest, flags map[string]bool, version uint64) (any, error) {
	p.mu.Lock()
	w := p.space
	if ctx.Err() != nil || !w.matches(req.Scope, req.Revision, version) || !w.options["localRecall"] {
		p.mu.Unlock()
		return nil, denied
	}
	if flags["longMemory"] != w.options["longMemory"] {
		p.mu.Unlock()
		return nil, denied
	}
	if p.deps.QueryKnowledge == nil || !flags["longMemory"] || req.UserID == "" || req.UserID == "local" {
		defer p.mu.Unlock()
		return w.search(req.Arguments)
	}
	q, n, enabled, err := w.parseSearch(req.Arguments)
	if err != nil {
		p.mu.Unlock()
		return nil, err
	}
	if q.Cursor != "" || len(q.Sources) > 0 && !slices.Contains(q.Sources, "experience") {
		defer p.mu.Unlock()
		return w.searchPage(q, n, enabled)
	}
	p.mu.Unlock()

	query, cancel := context.WithTimeout(ctx, 55*time.Millisecond)
	docs := p.deps.QueryKnowledge(query, req.Scope, req.Revision, strings.TrimSpace(q.Query))
	if query.Err() != nil {
		docs = nil
	}
	cancel()
	current, epoch := p.deps.Settings(req.UserID)
	if epoch != version || !current["localRecall"] || !current["longMemory"] || !p.deps.Valid(req.Scope) {
		return nil, denied
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if ctx.Err() != nil || w != p.space || !w.matches(req.Scope, req.Revision, epoch) {
		return nil, denied
	}
	w.mergeKnowledge(docs)
	return w.searchPage(q, n, enabled)
}

// mergeKnowledge 职责：按记录标识复用热集引用；边界：只放进私有回读表，不自动附带到下轮请求。
func (w *workspace) mergeKnowledge(docs []Document) {
	if len(docs) == 0 {
		return
	}
	// 本页查询与未消费的分页快照优先保留。连续不同检索不能耗尽容量后永久看不到新文档。
	keep := make(map[string]bool, len(docs))
	for _, doc := range docs[:min(len(docs), 40)] {
		keep[doc.ID] = true
	}
	pending := map[string]bool{}
	for _, page := range w.pages {
		for _, ref := range page.refs[page.index:] {
			pending[ref] = true
		}
	}
	var unused []string
	known := map[string]bool{}
	for _, doc := range w.documents {
		if doc.Kind == "knowledge" {
			known[doc.ID] = true
		}
	}
	count := 0
	for _, i := range w.refs {
		if i.Kind == "knowledge" {
			known[i.Source] = true
			if !keep[i.Source] && !pending[i.Ref] {
				unused = append(unused, i.Ref)
			}
			count++
		}
	}
	for _, doc := range docs[:min(40, len(docs))] {
		if count >= 64 && len(unused) == 0 {
			break
		}
		if doc.Kind != "knowledge" || doc.ID == "" || known[doc.ID] || doc.Version == 0 || doc.Fingerprint != "" ||
			len(doc.Body) == 0 || len(doc.Body) > 8192 || !utf8.ValidString(doc.Body) {
			continue
		}
		if count >= 64 {
			delete(w.refs, unused[0])
			unused = unused[1:]
			count--
		}
		ref := w.offer("knowledge", doc.Body, "context_read", doc.ID)
		i := w.refs[ref]
		i.Revision = doc.Version
		i.Freshness = "historical"
		w.refs[ref] = i
		known[doc.ID] = true
		count++
	}
}

// isKnowledge 职责：热投影中的用户知识沿用经验分类，按需取得的正文只在工具输出时映射到同一类别。
func (w *workspace) isKnowledge(ref string) bool {
	return w.refs[ref].Kind == "knowledge" || w.documents[ref].Kind == "knowledge"
}

// canSearch 职责：经验与知识共用搜索来源，但各自独立授权，避免其中一个开关替另一项放行。
func (w *workspace) canSearch(i item) bool {
	if w.isKnowledge(i.Ref) {
		return w.options["longMemory"]
	}
	return i.Kind != "experience" || w.options["experiences"]
}

// knowledgeSummary 职责：让靠近分块末尾的命中也可见；边界：摘要不超过原有字节上限。
func knowledgeSummary(text, needle string) string {
	start := strings.Index(strings.ToLower(text), needle)
	if start <= 0 || start >= len(text) {
		return prefix(text, 512)
	}
	start = max(0, start-96)
	for start > 0 && !utf8.RuneStart(text[start]) {
		start--
	}
	return prefix(text[start:], 512)
}
