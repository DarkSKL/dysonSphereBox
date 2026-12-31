package agent

// 文件职责：派生写入和跨轮授权投影。使用：仅前台持久化。边界：不信任原会话及工具提交的身份。
import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	h "DysonSphereBox/agent/harness"
	m "DysonSphereBox/agent/model"
	engine "DysonSphereBox/agent/plugins/contextengine"
)

// contextBinding 职责：绑定角色和来源版本；边界：不序列化存档或位置原文。
func (b *contextHost) contextBinding(q h.ContextScope, r h.ContextRevision) string {
	bytes, _ := json.Marshal([]any{q.Role, q.InstanceID, r.Policy, r.Config, r.GameSessionID, r.SaveID, r.Location, r.ControlEpoch, r.Catalog, r.PlanEpoch})
	return fmt.Sprintf("%x", sha256.Sum256(bytes))
}

// contextSave 职责：从写回代次获取有界队列；边界：无全局身份、代次或授权时直接抛弃派生。
func (s *AgentService) contextSave(q h.ContextScope, r h.ContextRevision, d engine.Derived) bool {
	if q.UserID == "local" || !s.validContextScope(q) || s.contextRevision(q.SessionID, r.Registry) != r || len(d.Body) > 8192 {
		return false
	}
	state := &s.contextHost
	state.mu.Lock()
	valid := state.initialized && state.owner == q.UserID && state.clear != nil
	f := state.config.Flags
	state.mu.Unlock()
	if !valid {
		return false
	}
	row := m.ContextRecord{Owner: q.UserID, ID: d.ID, Kind: d.Kind, Body: d.Body, Source: d.Source, SessionID: q.SessionID, Generation: q.Generation, SourceRef: state.contextBinding(q, r), Fingerprint: d.Fingerprint, Revision: d.Revision, Status: "active"}
	switch d.Kind {
	case "memory":
		if !f["workingMemory"] || !f["longMemory"] {
			return false
		}
	case "checkpoint":
		if !f["workingMemory"] || !f["checkpoints"] {
			return false
		}
	case "sample":
		if !f["experiences"] {
			return false
		}
		role, _ := json.Marshal([]string{q.Role, q.InstanceID})
		row.Conditions = string(role)
	case "stat":
		if !f["passiveLearning"] {
			return false
		}
	case "diagnostic":
		if !f["diagnostics"] {
			return false
		}
	default:
		return false
	}
	s.mu.Lock()
	writer := s.writer
	s.mu.Unlock()
	if writer == nil || !writer.PutContext(row) {
		state.failed.Store(true)
		return false
	}
	return true
}

// contextRecall 职责：冷加载时校验来源、契约和工作区；边界：只查用户主动允许的记录。
func (s *AgentService) contextRecall(ctx context.Context, q h.ContextScope, r h.ContextRevision) []engine.Document {
	if q.UserID == "local" || !s.validContextScope(q) {
		return nil
	}
	db, err := s.contextStore(ctx)
	if err != nil || db.Owner != q.UserID {
		return nil
	}
	options, _ := s.contextFlags(q.UserID)
	binding := s.contextHost.contextBinding(q, r)
	authorized := s.contextSources(q.SessionID)
	list := []engine.Document{}
	for _, k := range []string{"memory", "checkpoint", "experience", "knowledge", "stat"} {
		query := db.Query(k)
		switch k {
		case "memory":
			if !options["workingMemory"] || !options["longMemory"] {
				continue
			}
			query = query.Where("session_id=? AND source_ref=? AND status=?", q.SessionID, binding, "active").Limit(1)
		case "checkpoint":
			if !options["workingMemory"] || !options["checkpoints"] {
				continue
			}
			query = query.Where("session_id=? AND source_ref=? AND status=?", q.SessionID, binding, "active").Limit(1)
		case "experience":
			if !options["experiences"] {
				continue
			}
			query = query.Where("status=? AND (session_id=? OR session_id='')", "trusted", q.SessionID).Limit(24)
		case "stat":
			if !options["passiveLearning"] {
				continue
			}
			query = query.Where("session_id=? AND source_ref=? AND status=?", q.SessionID, binding, "active").Limit(64)
		case "knowledge":
			if !options["longMemory"] {
				continue
			}
			query = query.Where("status=?", "active").Limit(32)
		}
		var rows []m.ContextRecord
		if query.Order("updated_at desc,id").Find(&rows).Error != nil {
			s.contextHost.failed.Store(true)
			return nil
		}
		for _, v := range rows {
			if v.SchemaVersion != 1 || len(v.Body) > 8192 || !authorized.permits(v) {
				continue
			}
			text := v.Body
			if v.Kind == "experience" && v.Source == "learner" {
				event, err := db.Get("sample", v.SourceRef)
				if err != nil || event.Fingerprint != v.Fingerprint || event.Status != "completed" || event.SessionID != v.SessionID {
					continue
				}
			}
			if k == "experience" {
				text = strings.Join([]string{v.Conditions, text, v.Limitations}, "\n")
			}
			list = append(list, engine.Document{ID: v.ID, Version: v.Revision, Kind: v.Kind, Body: text, Fingerprint: v.Fingerprint})
		}
	}
	return list
}

// validLearningBinding 职责：只允许同当前来源代次的样本；边界：恢复旧档也必须复核当前授权身份。
func (s *AgentService) validLearningBinding(sample m.ContextRecord) bool {
	var actor []string
	if json.Unmarshal([]byte(sample.Conditions), &actor) != nil || len(actor) != 2 || actor[0] == "" || actor[1] == "" {
		return false
	}
	s.mu.Lock()
	chat := s.sessions[sample.SessionID]
	ok := chat != nil && chat.generation == sample.Generation && !s.closed && (s.activeChat == "" || s.activeChat == sample.SessionID)
	s.mu.Unlock()
	if !ok {
		return false
	}
	scope := h.ContextScope{Role: actor[0], InstanceID: actor[1]}
	rev := s.contextRevision(sample.SessionID, 0)
	return sample.SourceRef == s.contextHost.contextBinding(scope, rev)
}

type contextSources map[string]bool

// contextSources 职责：复用宿主同版目录；使用：事务外一次生成；边界：不会在持库锁时刷新策略。
func (s *AgentService) contextSources(session string) contextSources {
	var projection turnProjection
	projection.projectCatalog(s.contextView(session))
	out := contextSources{}
	for _, c := range projection.input.Candidates {
		if c.Fingerprint != "" {
			out[c.Fingerprint] = true
		}
	}
	return out
}
func (visible contextSources) permits(row m.ContextRecord) bool {
	if row.Status == "deleted" {
		return false
	}
	if row.Fingerprint == "" {
		return row.Kind != "sample" && row.Source != "learner"
	}
	return visible[row.Fingerprint]
}

// contextAutoLearn 职责：派生成功后通知本地后台；使用：合并短时间内的样本；边界：只走已提交样本。
func (s *AgentService) contextAutoLearn(id string) {
	a := &s.contextHost
	a.mu.Lock()
	c, owner := a.config, a.owner
	enabled := a.initialized && a.enqueue != nil && c.Flags["background"] && (c.Flags["autoSummarize"] || c.Flags["suggestRevision"]) && c.Flags["experiences"] && c.Daily > 0
	epoch := a.epoch.Load()
	a.mu.Unlock()
	if !enabled {
		return
	}
	s.mu.Lock()
	writer := s.writer
	s.mu.Unlock()
	if writer == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if writer.Flush(ctx) != nil || a.epoch.Load() != epoch {
			return
		}
		current, ok := s.gatewayUserID()
		if !ok || current != owner {
			return
		}
		_, _ = s.submitLearning(ContextLearningRequest{SampleID: id, SlotRevision: c.version(), RequestID: id}, true)
	}()
}
