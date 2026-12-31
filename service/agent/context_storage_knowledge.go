package agent

// 文件职责：从同一用户的知识库按需取回文本。边界：没有前端入口，不接受 SQL、文件路径、模型指定的所有者或会话。
import (
	"context"
	"strings"
	"unicode/utf8"

	h "DysonSphereBox/agent/harness"
	m "DysonSphereBox/agent/model"
	engine "DysonSphereBox/agent/plugins/contextengine"
	"DysonSphereBox/agent/store"
	"DysonSphereBox/core"
)

// knowledgeAccess 职责：核对当前授权、全局版本和会话；使用：文件库查询前后各检查一次。
func (s *AgentService) knowledgeAccess(q h.ContextScope, r h.ContextRevision) bool {
	k := s.kernel.Load()
	if k == nil || q.UserID == "" || q.UserID == "local" || s.configBusy.Load() || !s.validContextScope(q) {
		return false
	}
	flags, _ := s.contextFlags(q.UserID)
	return flags["longMemory"] && flags["localRecall"] && s.contextEnabled(engine.ID) &&
		k.rt.Version() == r.Registry && k.rt.ContextEpoch() == r.Mount && s.permissionVersion.Load() == r.Policy && core.ConfigRevision() == r.Config
}

// queryKnowledge 职责：把插件请求降为受限的普通文本查询；边界：拒绝授权变化期间完成的结果。
func (s *AgentService) queryKnowledge(ctx context.Context, q h.ContextScope, r h.ContextRevision, text string) []engine.Document {
	text = strings.TrimSpace(text)
	if ctx.Err() != nil || text == "" || !utf8.ValidString(text) || utf8.RuneCountInString(text) > 256 || strings.ContainsRune(text, 0) {
		return nil
	}
	epoch := s.contextHost.epoch.Load()
	if !s.knowledgeAccess(q, r) {
		return nil
	}
	db, err := s.contextStore(ctx)
	if err != nil || db.Owner != q.UserID || epoch != s.contextHost.epoch.Load() {
		return nil
	}
	docs := knowledgeMatches(db, text)
	if ctx.Err() != nil || !s.knowledgeAccess(q, r) || epoch != s.contextHost.epoch.Load() {
		return nil
	}
	return docs
}

// knowledgeMatches 职责：复用租户、现行版本和删除屏障。只查无会话及工具依赖的用户导入或修订正文。
// 边界：字面子串由参数绑定，百分号和下划线无通配含义；最多返回热集大小加八个候选。
func knowledgeMatches(db store.ContextStore, text string) []engine.Document {
	var rows []m.ContextRecord
	result := db.Query("knowledge").Select("id, revision, body").
		Where("status = ? AND source IN ? AND schema_version = ?", "active", []string{"import", "user"}, 1).
		Where("session_id = '' AND source_ref = '' AND fingerprint = ''").
		Where("instr(lower(body), lower(?)) > 0", text).
		Where("length(CAST(body AS BLOB)) BETWEEN 1 AND 8192").
		Order("updated_at DESC, id").Limit(40).Find(&rows)
	if result.Error != nil {
		return nil
	}
	docs := make([]engine.Document, 0, len(rows))
	for _, row := range rows {
		if row.ID == "" || row.Revision == 0 || !utf8.ValidString(row.Body) {
			continue
		}
		docs = append(docs, engine.Document{ID: row.ID, Kind: "knowledge", Body: row.Body, Version: row.Revision})
	}
	return docs
}
