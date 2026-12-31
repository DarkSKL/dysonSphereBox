package agent

// 文件职责：管理只读清单和授权版本。使用：所有 SQL 由真实身份限定。边界：导入与插件写回不能伪造用户确认。
import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	m "DysonSphereBox/agent/model"
	"DysonSphereBox/agent/store"
	"unicode/utf8"
)

// ContextEntry 职责：管理页公开投影；边界：隐藏用户、内部参数、连接、样本标识和工具契约。
type ContextEntry struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Revision    string `json:"revision"`
	Status      string `json:"status"`
	Summary     string `json:"summary"`
	Body        string `json:"body"`
	Source      string `json:"source"`
	Evidence    string `json:"evidence"`
	Conditions  string `json:"conditions"`
	Limitations string `json:"limitations"`
	UpdatedAt   int64  `json:"updatedAt"`
}

// ContextList 职责：限定一页请求；边界：游标不是 SQL。
type ContextList struct {
	Kind   string `json:"kind"`
	Status string `json:"status"`
	Cursor string `json:"cursor"`
	Limit  int    `json:"limit"`
}

// ContextPage 职责：返回摘要与后继位置；边界：未可见内容不计数。
type ContextPage struct {
	Items      []ContextEntry `json:"items"`
	NextCursor string         `json:"nextCursor"`
}

// ContextKey 职责：管理项选择；边界：只接受不透明 ID。
type ContextKey struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// ContextOperation 职责：单次用户变更；边界：强制版本比较。
type ContextOperation struct {
	Kind             string `json:"kind"`
	ID               string `json:"id"`
	ExpectedRevision string `json:"expectedRevision"`
	Operation        string `json:"operation"`
	Body             string `json:"body"`
}

func contextError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.Invalid), errors.Is(err, store.Conflict), errors.Is(err, store.Busy), errors.Is(err, store.Unavailable), errors.Is(err, store.Budget):
		return err
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("TIMEOUT")
	default:
		return errors.New("STORE_ERROR")
	}
}
func (k ContextKey) valid() bool {
	return slices.Contains([]string{"knowledge", "experience", "checkpoint", "memory", "diagnostic", "sample"}, k.Kind) && len(k.ID) <= 128 && strings.TrimSpace(k.ID) != ""
}
func (r *ContextEntry) fill(v m.ContextRecord, full bool) {
	*r = ContextEntry{ID: v.ID, Kind: v.Kind, Revision: strconv.FormatUint(v.Revision, 10), Status: v.Status, Source: v.Source, UpdatedAt: v.UpdatedAt}
	if v.Status == "deleted" {
		return
	}
	if v.Kind == "sample" {
		r.Summary = "脱敏事件 · 等待复核"
	} else {
		r.Summary = strings.TrimSpace(v.Body)
		if len(r.Summary) > 512 {
			end := 512
			for !utf8.RuneStart(r.Summary[end]) {
				end--
			}
			r.Summary = r.Summary[:end]
		}
	}
	if !full {
		return
	}
	r.Body, r.Conditions, r.Limitations = v.Body, v.Conditions, v.Limitations
	if v.Kind == "experience" {
		switch v.Source {
		case "learner":
			r.Evidence = "来源为真实事件的模型建议，尚需独立核验"
		case "verified":
			r.Evidence = "由用户手动确认"
		case "import":
			r.Evidence = "导入文本，无本机实证"
		default:
			r.Evidence = "用户笔记"
		}
	}
}

func (s *AgentService) contextVisible(db store.ContextStore, auth contextSources, row m.ContextRecord) bool {
	if row.Owner != db.Owner || row.SchemaVersion != 1 || !auth.permits(row) {
		return false
	}
	if row.Kind == "experience" && row.Source == "learner" {
		sample, err := db.Get("sample", row.SourceRef)
		if err != nil || sample.Fingerprint != row.Fingerprint || sample.Status == "deleted" {
			return false
		}
	}
	return true
}

// ListContextEntries 职责：一次授权、逐行过滤和有限翻页；边界：不返回私有请求和隐藏目录。
func (s *AgentService) ListContextEntries(in ContextList) (ContextPage, error) {
	out := ContextPage{Items: []ContextEntry{}}
	if !(ContextKey{in.Kind, "list"}).valid() || len(in.Cursor) > 128 || in.Limit < 0 || in.Limit > 50 {
		return out, store.Invalid
	}
	if in.Limit == 0 {
		in.Limit = 20
	}
	if in.Status != "" && !slices.Contains([]string{"candidate", "pending", "trusted", "suspect", "expired", "archived", "disabled", "active", "failed", "completed"}, in.Status) {
		return out, store.Invalid
	}
	ctx, cancel := store.ContextTimeout()
	defer cancel()
	db, err := s.contextStore(ctx)
	if err != nil {
		return out, err
	}
	epoch := s.contextHost.epoch.Load()
	visible := s.contextSources("")
	query := db.Query(in.Kind)
	if in.Status != "" {
		query = query.Where("status=?", in.Status)
	}
	if in.Cursor != "" {
		query = query.Where("id>?", in.Cursor)
	}
	var rows []m.ContextRecord
	if err = query.Order("id").Limit(256).Find(&rows).Error; err != nil {
		return out, contextError(err)
	}
	for _, v := range rows {
		if len(out.Items) >= in.Limit {
			break
		}
		if !s.contextVisible(db, visible, v) {
			continue
		}
		var entry ContextEntry
		entry.fill(v, false)
		out.Items = append(out.Items, entry)
	}
	if len(out.Items) == in.Limit {
		out.NextCursor = out.Items[len(out.Items)-1].ID
	} else if len(rows) == 256 {
		out.NextCursor = rows[255].ID
	}
	if user, ok := s.gatewayUserID(); !ok || user != db.Owner || epoch != s.contextHost.epoch.Load() {
		return ContextPage{}, store.Unavailable
	}
	return out, nil
}

// GetContextEntry 职责：按当前版本返回正文；边界：未找到、授权失败或失效同码。
func (s *AgentService) GetContextEntry(k ContextKey) (ContextEntry, error) {
	var out ContextEntry
	if !k.valid() {
		return out, store.Invalid
	}
	ctx, cancel := store.ContextTimeout()
	defer cancel()
	db, err := s.contextStore(ctx)
	if err != nil {
		return out, err
	}
	epoch := s.contextHost.epoch.Load()
	row, err := db.Get(k.Kind, k.ID)
	if err != nil || !s.contextVisible(db, s.contextSources(row.SessionID), row) {
		return out, store.Unavailable
	}
	if user, ok := s.gatewayUserID(); !ok || user != db.Owner || epoch != s.contextHost.epoch.Load() {
		return out, store.Unavailable
	}
	out.fill(row, true)
	return out, nil
}

// revise 职责：用户操作生成新版本；使用：只重置建议，不补验证次数；边界：再启用不自动可信。
func (in ContextOperation) revise(row *m.ContextRecord) error {
	if in.Operation == "delete" {
		row.Status = "deleted"
		return nil
	}
	if row.Kind != "experience" && row.Kind != "knowledge" {
		return store.Invalid
	}
	if row.Kind == "knowledge" && in.Operation != "edit" {
		return store.Invalid
	}
	switch in.Operation {
	case "edit":
		if strings.TrimSpace(in.Body) == "" || len(in.Body) > 8192 || !utf8.ValidString(in.Body) || strings.ContainsRune(in.Body, 0) {
			return store.Invalid
		}
		row.Body = in.Body
		row.Conditions, row.Limitations, row.Evidence = "", "", ""
		row.Source = "user"
		if row.Kind == "experience" {
			row.Status = "pending"
		}
	case "confirm":
		if row.Status != "candidate" && row.Status != "pending" {
			return store.Invalid
		}
		row.Status = "trusted"
		row.Evidence = "user"
	case "deny":
		row.Status = "suspect"
	case "disable":
		row.Status = "disabled"
	case "archive":
		row.Status = "archived"
	case "restore":
		if row.Status != "disabled" && row.Status != "archived" && row.Status != "expired" {
			return store.Invalid
		}
		row.Status = "pending"
	default:
		return store.Invalid
	}
	return nil
}

// ChangeContextEntry 职责：根据版本串执行管理事务；使用：任何修改撤回旧投影；边界：不允许管理页直接写入台账。
func (s *AgentService) ChangeContextEntry(in ContextOperation) (ContextEntry, error) {
	var out ContextEntry
	state := &s.contextHost
	if !state.change.TryLock() {
		return out, store.Busy
	}
	defer state.change.Unlock()
	if !(ContextKey{in.Kind, in.ID}).valid() || in.Operation != "edit" && in.Body != "" {
		return out, store.Invalid
	}
	ctx, cancel := store.ContextTimeout()
	defer cancel()
	db, err := s.contextStore(ctx)
	if err != nil {
		return out, err
	}
	if !s.contextAllowed(db.Owner, in.Kind, in.Operation != "delete") {
		return out, store.Unavailable
	}
	before, err := db.Get(in.Kind, in.ID)
	if err != nil {
		return out, store.Unavailable
	}
	visible := s.contextSources(before.SessionID)
	s.contextInvalidate()
	defer s.contextInvalidate()
	epoch := state.epoch.Load()
	err = db.Transaction(func(tx store.ContextStore) error {
		row, err := tx.Get(in.Kind, in.ID)
		if err != nil || !s.contextVisible(tx, visible, row) {
			return store.Unavailable
		}
		if in.ExpectedRevision != strconv.FormatUint(row.Revision, 10) {
			return store.Conflict
		}
		if err = in.revise(&row); err != nil {
			return err
		}
		if row.Status == "deleted" && row.Kind == "sample" {
			if err := tx.DB.Where("owner=? AND kind='experience' AND source_ref=?", db.Owner, row.ID).Delete(&m.ContextRecord{}).Error; err != nil {
				return err
			}
		}
		if err = tx.Write(&row); err != nil {
			return err
		}
		if epoch != state.epoch.Load() {
			return store.Conflict
		}
		out.fill(row, true)
		return nil
	})
	if err != nil {
		return ContextEntry{}, contextError(err)
	}
	if user, ok := s.gatewayUserID(); !ok || user != db.Owner {
		return ContextEntry{}, store.Unavailable
	}
	return out, nil
}
