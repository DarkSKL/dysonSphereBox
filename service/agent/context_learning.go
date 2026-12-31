package agent

// 文件职责：绑定受控学习任务和独立模型。使用：手动提交与后台复用同一检查。边界：禁用空槽回退、工具调用、自动重发。
import (
	"DysonSphereBox/core"
	"context"
	"encoding/json"
	"strings"

	a "DysonSphereBox/agent/constant"
	"DysonSphereBox/agent/llm"
	m "DysonSphereBox/agent/model"
	learn "DysonSphereBox/agent/plugins/learner"
	"DysonSphereBox/agent/store"
	"github.com/google/uuid"
)

// ContextLearningRequest 职责：只允许引用已存在的脱敏样本；边界：不接收正文和来源。
type ContextLearningRequest struct {
	SampleID     string `json:"sampleID"`
	SlotRevision string `json:"slotRevision"`
	RequestID    string `json:"requestID"`
}

// ContextLearningResult 职责：表示已受理或待机；边界：不是模型成功通知。
type ContextLearningResult struct {
	JobID  string `json:"jobID"`
	Reason string `json:"reason"`
}

// RequestLearning 职责：提交用户明确请求；边界：不等待模型。
func (s *AgentService) RequestLearning(input ContextLearningRequest) (ContextLearningResult, error) {
	return s.submitLearning(input, false)
}

func (s *AgentService) submitLearning(input ContextLearningRequest, automatic bool) (ContextLearningResult, error) {
	var out ContextLearningResult
	if len(input.SampleID) > 128 || strings.TrimSpace(input.SampleID) == "" || len(input.RequestID) > 128 || strings.TrimSpace(input.RequestID) == "" || input.SlotRevision == "" {
		return out, store.Invalid
	}
	state := &s.contextHost
	epoch := state.epoch.Load()
	settings, err := s.GetContextSettings()
	if err != nil {
		return out, err
	}
	if settings.AccessMode != "verified" || settings.ReadOnly {
		return out, store.Unavailable
	}
	if automatic {
		state.mu.Lock()
		valid := state.initialized && state.config.version() == input.SlotRevision
		state.mu.Unlock()
		if !valid {
			return out, store.Conflict
		}
		input.SlotRevision = settings.SlotRevision
	}
	if settings.SlotRevision != input.SlotRevision {
		return out, store.Conflict
	}
	state.mu.Lock()
	cached, exists := state.requests[input.RequestID]
	epochMatches := state.owner != "" && state.epoch.Load() == epoch
	state.mu.Unlock()
	if exists && epochMatches {
		if cached.Sample != input.SampleID || cached.Slot != input.SlotRevision {
			return out, store.Conflict
		}
		if owner, ok := s.gatewayUserID(); !ok || owner != cached.Owner {
			return out, store.Unavailable
		}
		out.JobID = cached.Job
		return out, nil
	}
	if settings.LearnerReason != "" {
		out.Reason = settings.LearnerReason
		return out, nil
	}
	ctx, cancel := store.ContextTimeout()
	defer cancel()
	db, err := s.contextStore(ctx)
	if err != nil {
		return out, err
	}
	row, err := db.Get("sample", input.SampleID)
	if err != nil || row.Status != "active" || !s.contextSources(row.SessionID).permits(row) {
		return out, store.Unavailable
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.enqueue == nil || !state.initialized || state.owner != db.Owner || state.epoch.Load() != epoch {
		return out, store.Unavailable
	}
	if state.requests == nil {
		state.requests = map[string]learn.Task{}
	}
	if prev, ok := state.requests[input.RequestID]; ok {
		if prev.Sample != row.ID || prev.Slot != input.SlotRevision {
			return out, store.Conflict
		}
		out.JobID = prev.Job
		return out, nil
	}
	for _, prev := range state.requests {
		if prev.Sample == row.ID {
			return out, store.Conflict
		}
	}
	if len(state.requests) >= 1024 {
		return out, store.Busy
	}
	task := learn.Task{Owner: db.Owner, Sample: row.ID, Job: uuid.NewString(), Slot: input.SlotRevision, Session: row.SessionID, Epoch: epoch, Automatic: automatic}
	if err = state.enqueue(task); err != nil {
		return out, store.Busy
	}
	state.requests[input.RequestID] = task
	state.recentID, state.recentState = task.Job, "queued"
	out.JobID = task.Job
	return out, nil
}

func (s *AgentService) contextLearnerDeps() learn.Deps {
	state := &s.contextHost
	return learn.Deps{
		Attach: func(enqueue func(learn.Task) error, cancel func()) {
			state.mu.Lock()
			state.enqueue, state.cancel = enqueue, cancel
			state.mu.Unlock()
			if enqueue == nil {
				state.epoch.Add(1)
			}
		},
		Reserve: s.reserveLearning, Call: s.callLearning, Commit: s.commitLearning, Finish: s.finishLearning,
	}
}

// learningScope 职责：逐次核对代次、授权槽、样本和契约；边界：每次均按当前账户读，禁止携带旧模型写回。
func (s *AgentService) learningScope(ctx context.Context, t learn.Task) (store.ContextStore, contextConfig, m.ContextRecord, error) {
	var zero m.ContextRecord
	var c contextConfig
	db, err := s.contextStore(ctx)
	if err != nil || db.Owner != t.Owner || s.contextHost.epoch.Load() != t.Epoch || !s.contextEnabled(learn.ID) || !s.contextEnabled("contextengine") {
		return db, c, zero, store.Unavailable
	}
	c, err = s.contextConfigFor(db.Owner)
	s.contextHost.mu.Lock()
	matches := s.contextHost.stamp+"."+c.version() == t.Slot && s.contextHost.owner == t.Owner
	s.contextHost.mu.Unlock()
	if err != nil || !matches || c.Daily <= 0 || c.Slot.Provider == "" || c.Slot.Provider == a.AccountProvider || !c.Flags["experiences"] || c.Slot.Provider != a.LocalProvider && !c.Flags["allowExternal"] {
		return db, c, zero, store.Unavailable
	}
	sample, err := db.Get("sample", t.Sample)
	if err != nil || sample.SessionID == "" || sample.SessionID != t.Session || !s.contextSources(t.Session).permits(sample) || (sample.Source != "recovery" && sample.Source != "counter") || len(sample.Body) > 4096 {
		return db, c, zero, store.Unavailable
	}
	if t.Automatic && (!c.Flags["background"] || sample.Source == "counter" && !c.Flags["suggestRevision"] || sample.Source == "recovery" && !c.Flags["autoSummarize"]) {
		return db, c, zero, store.Unavailable
	}
	if !s.validLearningBinding(sample) {
		return db, c, zero, store.Unavailable
	}
	if sample.SourceRef == "" || sample.SchemaVersion != 1 || ctx.Err() != nil || s.contextHost.epoch.Load() != t.Epoch {
		return db, c, zero, store.Unavailable
	}
	return db, c, sample, nil
}

// reserveLearning 职责：先提交预算；使用：仅已落库且有证据的样本；边界：只有固定事件结构可出站。
func (s *AgentService) reserveLearning(ctx context.Context, t learn.Task, bound int) (string, error) {
	db, c, row, err := s.learningScope(ctx, t)
	if err != nil {
		return "", err
	}
	if err = db.Reserve(row, c.version(), t.Job, bound, c.Daily); err != nil {
		return "", err
	}
	return row.Body, nil
}

// callLearning 职责：独立限时、限量借用；使用：正文绝不进入追踪；边界：缺计量不结算为零。
func (s *AgentService) callLearning(ctx context.Context, t learn.Task, body string, maxOutput int) (string, *int, error) {
	_, cfg, sample, err := s.learningScope(ctx, t)
	if err != nil || sample.Status != "pending" || sample.Body != body || len(body)+len(learn.Instruction) > 4096 {
		return "", nil, store.Unavailable
	}
	conn, release, err := s.borrowSelectedModel(ctx, cfg.Slot)
	if err != nil {
		return "", nil, store.Unavailable
	}
	defer release()
	if _, _, again, err := s.learningScope(ctx, t); err != nil || again.Revision != sample.Revision || ctx.Err() != nil {
		return "", nil, store.Unavailable
	}
	conn.MaxTokens = maxOutput
	conn.TimeoutSeconds = 30
	var usage *int
	reply, err := llm.NewClient(conn).CompleteTraced(ctx, []llm.Message{{Role: "system", Content: learn.Instruction}, {Role: "user", Content: body}}, nil, func(event llm.TraceEvent) {
		u := event.Usage
		if u.Input != nil && u.Output != nil && *u.Input >= 0 && *u.Output >= 0 && *u.Input < 1<<31 && *u.Output < 1<<31 {
			actual := int(*u.Input + *u.Output)
			usage = &actual
		}
	})
	if err != nil || len(reply.ToolCalls) > 0 {
		return "", usage, store.Unavailable
	}
	return reply.Content, usage, nil
}

// commitLearning 职责：只追加待核验候选；边界：撤权、删除或作业替换一律拒绝。
func (s *AgentService) commitLearning(ctx context.Context, t learn.Task, p learn.Proposal) error {
	db, _, sample, err := s.learningScope(ctx, t)
	if err != nil || sample.Status != "pending" {
		return store.Unavailable
	}
	return db.Transaction(func(tx store.ContextStore) error {
		latest, err := tx.Get("sample", sample.ID)
		if err != nil || latest.Revision != sample.Revision || latest.Status != "pending" || ctx.Err() != nil || s.contextHost.epoch.Load() != t.Epoch {
			return store.Unavailable
		}
		var block int64
		if err = tx.Query("experience").Where("fingerprint=? AND status IN ?", sample.Fingerprint, []string{"disabled", "archived"}).Count(&block).Error; err != nil || block > 0 {
			return store.Unavailable
		}
		aliases, _ := json.Marshal(p.Evidence)
		if sample.Source == "counter" {
			var prior m.ContextRecord
			if err = tx.Query("experience").Where("session_id=? AND fingerprint=? AND status=? AND evidence=?", sample.SessionID, sample.Fingerprint, "suspect", sample.ID).Limit(1).Find(&prior).Error; err != nil || prior.ID == "" {
				return store.Unavailable
			}
		}
		candidate := m.ContextRecord{Kind: "experience", Source: "learner", SessionID: sample.SessionID, SourceRef: sample.ID, Generation: sample.Generation, Fingerprint: sample.Fingerprint, Status: "candidate", Conditions: p.Conditions, Body: p.Advice, Limitations: p.Limitations, Evidence: string(aliases)}
		var duplicate m.ContextRecord
		if err = tx.Query("experience").Where("fingerprint=? AND conditions=? AND body=? AND status IN ?", sample.Fingerprint, candidate.Conditions, candidate.Body, []string{"candidate", "pending", "trusted"}).Limit(1).Find(&duplicate).Error; err != nil {
			return err
		}
		if duplicate.ID == "" {
			if err = tx.Write(&candidate); err != nil {
				return err
			}
		}
		latest.Status = "completed"
		if err = tx.Write(&latest); err != nil {
			return err
		}
		if ctx.Err() != nil || s.contextHost.epoch.Load() != t.Epoch {
			return store.Unavailable
		}
		return nil
	})
}

// finishLearning 职责：撤回后独立结算旧租户原作业；边界：未知开销保留，不覆写新槽的任务状态。
func (s *AgentService) finishLearning(t learn.Task, state string, usage *int) {
	a := &s.contextHost
	a.mu.Lock()
	if a.owner == t.Owner && a.recentID == t.Job {
		a.recentState = state
	}
	a.mu.Unlock()
	ctx, cancel := store.ContextTimeout()
	defer cancel()
	if core.GLOBAL.DB == nil {
		return
	}
	db := store.ContextStore{DB: core.GLOBAL.DB.WithContext(ctx), Owner: t.Owner}
	if err := db.Settle(t.Job, state, usage); err != nil {
		a.failed.Store(true)
	}
	if state == "completed" {
		return
	}
	_ = db.Transaction(func(tx store.ContextStore) error {
		row, err := tx.Get("sample", t.Sample)
		if err != nil || row.Status != "pending" {
			return nil
		}
		row.Status = state
		return tx.Write(&row)
	})
}
