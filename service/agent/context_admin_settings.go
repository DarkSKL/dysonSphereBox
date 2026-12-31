package agent

// 文件职责：二级开关、独立槽和预算快照。使用：主窗按预期版本整体提交。边界：不从主模型继承槽位。
import (
	a "DysonSphereBox/agent/constant"
	m "DysonSphereBox/agent/model"
	engine "DysonSphereBox/agent/plugins/contextengine"
	"DysonSphereBox/agent/store"
	"DysonSphereBox/core"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

type contextConfig struct {
	Flags    map[string]bool
	Slot     planningSlot
	Daily    int
	Revision uint64
}

// ContextFeature 职责：区分期望与实际；边界：待机不改变选择。
type ContextFeature struct {
	Requested bool   `json:"requested"`
	Effective bool   `json:"effective"`
	Reason    string `json:"reason"`
}

// ContextSettings 职责：受权设置快照；使用：主窗回显；边界：只传公开引用和安全计数。
type ContextSettings struct {
	AccessMode string `json:"accessMode"` // 账号设置、匿名、待核验或不可读。
	Issue      string `json:"issue"`      // 固定状态码。
	Notice     string `json:"notice"`     // 当前可操作范围。
	ReadOnly   bool   `json:"readOnly"`   // 不能写入私有资料时仍能显示。
	Temporary  bool   `json:"temporary"`  // 进程内偏好，不迁移到账号。

	Revision      string                    `json:"revision"`
	Features      map[string]ContextFeature `json:"features"`
	ModelSlot     PlanningModelDTO          `json:"modelSlot"`
	SlotRevision  string                    `json:"slotRevision"`
	Used          int                       `json:"used"`
	Reserved      int                       `json:"reserved"`
	DailyTokens   int                       `json:"dailyTokens"`
	LearnerReason string                    `json:"learnerReason"`
	JobID         string                    `json:"jobID"`
	JobState      string                    `json:"jobState"`
}

// ContextUpdate 职责：接收一次局部配置变更；边界：未知字段和值整体拒绝。
type ContextUpdate struct {
	ExpectedRevision string         `json:"expectedRevision"`
	Patch            map[string]any `json:"patch"`
}

func (c contextConfig) version() string { return strconv.FormatUint(c.Revision, 10) }

func (c *contextConfig) defaults() {
	c.Flags = map[string]bool{}
	for _, key := range []string{"workingMemory", "autoManage", "agentManage", "checkpoints", "perception", "dynamicTools", "skillSelection", "historySearch", "localRecall", "longMemory", "experiences", "passiveLearning", "compression", "adaptiveBudget", "sharedContext", "diagnostics", "background", "autoSummarize", "suggestRevision", "allowExternal"} {
		c.Flags[key] = key != "longMemory" && key != "sharedContext" && !c.learner(key)
	}
}

func (contextConfig) learner(k string) bool {
	return k == "background" || k == "autoSummarize" || k == "suggestRevision" || k == "allowExternal"
}

// GetContextSettings 职责：展示设置身份边界；使用：首次进入、身份变化和主开关重读；边界：不验证远端、不复用前任账户数据。
func (s *AgentService) GetContextSettings() (ContextSettings, error) {
	for range 2 {
		who := currentSettingsIdentity()
		out, err := s.settingsSnapshot(who)
		if who != currentSettingsIdentity() || errors.Is(err, store.Conflict) {
			continue
		}
		if err != nil {
			return s.safeContextSettings(who, settingsIssue(err)), nil
		}
		return out, nil
	}
	return s.safeContextSettings(currentSettingsIdentity(), store.Conflict.Error()), nil
}

// settingsSnapshot 职责：计算同一主体的真实开关与余额；使用：管理界面；边界：未核验时不进入账号存储和模型配置。
func (s *AgentService) settingsSnapshot(who settingsIdentity) (ContextSettings, error) {
	s.alignSettings(who)
	if who.mode == "pending" {
		return s.pendingSettings(who), nil
	}
	if who.owner == "" {
		return s.safeContextSettings(who, who.issue), nil
	}
	owner := who.owner
	c, err := s.contextConfigFor(owner)
	if err != nil {
		return ContextSettings{}, err
	}
	if s.kernel.Load() == nil && core.GLOBAL.DB != nil {
		if _, err = s.ensureHarness(); err != nil {
			return s.safeContextSettings(who, "PLUGIN_UNAVAILABLE"), nil
		}
	}
	if err = s.syncSettings(who, c); err != nil {
		return ContextSettings{}, err
	}
	out := ContextSettings{Features: map[string]ContextFeature{}, Revision: c.version(), SlotRevision: c.version(), ModelSlot: c.Slot.PlanningModelDTO, DailyTokens: c.Daily}
	enabled := s.contextEnabled(engine.ID)
	learning := s.contextEnabled("learner")

	out.AccessMode = who.mode
	out.Temporary = who.mode == "local"
	if out.Temporary {
		out.Notice = "当前使用本地临时工作区，偏好不写入账号。"
	}
	if owner != "local" {
		ctx, cancel := store.ContextTimeout()
		defer cancel()
		db, e := s.contextStore(ctx)
		if e != nil || db.Owner != owner {
			if e == nil {
				e = store.Conflict
			}
			return ContextSettings{}, e
		}
		out.Used, out.Reserved, e = db.Totals(time.Now().Format(time.DateOnly))
		if e != nil {
			return ContextSettings{}, e
		}
	}
	switch {
	case !learning:
		out.LearnerReason = "学习插件已关闭"
	case !enabled || !c.Flags["experiences"]:
		out.LearnerReason = "经验不可写"
	case owner == "local":
		out.LearnerReason = "请先登录已验证账号"
	case c.Slot.Provider == "":
		out.LearnerReason = "尚未选择独立模型"
	case !c.Flags["allowExternal"] && c.Slot.Provider != a.LocalProvider:
		out.LearnerReason = "未允许外发"
	case c.Daily-out.Used-out.Reserved < 8704:
		out.LearnerReason = "今日可用额度不足"
	default:
		if _, err := s.planningProfile(c.Slot); err != nil {
			out.LearnerReason = "所选模型已失效"
		}
	}
	for key, on := range c.Flags {
		reason := ""
		switch {
		case !on:
			reason = "已关闭"
		case c.learner(key):
			reason = out.LearnerReason
			if reason == "" && (key == "autoSummarize" || key == "suggestRevision") && !c.Flags["background"] {
				reason = "后台任务已关闭"
			}
		case !enabled:
			reason = "上下文引擎已关闭"
		case (key == "checkpoints" || key == "agentManage" || key == "autoManage") && !c.Flags["workingMemory"]:
			reason = "工作记忆已关闭"
		case owner == "local" && (key == "longMemory" || key == "experiences" || key == "checkpoints"):
			reason = "仅临时工作区"
		}
		out.Features[key] = ContextFeature{Requested: on, Effective: reason == "", Reason: reason}
	}
	state := &s.contextHost
	state.mu.Lock()
	if state.identity != who || state.owner != owner || !state.initialized || state.config.Revision != c.Revision {
		state.mu.Unlock()
		return ContextSettings{}, store.Conflict
	}
	out.Revision = state.stamp + "." + c.version()
	out.SlotRevision = out.Revision
	if who.mode == "verified" {
		out.JobID, out.JobState = state.recentID, state.recentState
	}
	state.mu.Unlock()
	if who.mode == "verified" && state.failed.Load() {
		v := out.Features["diagnostics"]
		v.Reason = "部分派生资料未保存"
		out.Features["diagnostics"] = v
	}
	return out, nil
}

func (s *AgentService) contextPatch(c *contextConfig, patch map[string]any) error {
	if len(patch) == 0 || len(patch) > 22 {
		return store.Invalid
	}
	for key, val := range patch {
		switch key {
		case "dailyTokens":
			n, ok := val.(float64)
			if !ok || n < 0 || n > 1000000 || float64(int(n)) != n {
				return store.Invalid
			}
			c.Daily = int(n)
		case "modelSlot":
			obj, ok := val.(map[string]any)
			provider, pok := obj["provider"].(string)
			model, mok := obj["model"].(string)
			if !ok || len(obj) != 2 || !pok || !mok || len(model) > 256 || len(provider) > 128 || provider == a.AccountProvider || strings.TrimSpace(model) != model || strings.TrimSpace(provider) != provider || (provider == "") != (model == "") {
				return store.Invalid
			}
			c.Slot = planningSlot{}
			if provider != "" {
				c.Slot.Provider, c.Slot.Model = provider, model
				profile, err := s.planningProfile(c.Slot)
				if err != nil {
					return errors.New("MODEL_UNAVAILABLE")
				}
				c.Slot.Endpoint = profile.BaseURL
			}
		default:
			flag, ok := val.(bool)
			_, known := c.Flags[key]
			if !ok || !known {
				return store.Invalid
			}
			c.Flags[key] = flag
		}
	}
	return nil
}

// UpdateContextSettings 职责：比较版本后原子发布；使用：一次修改只推进一次设置版本；边界：未知结果不重试。
func (s *AgentService) UpdateContextSettings(input ContextUpdate) (ContextSettings, error) {
	state := &s.contextHost
	if !state.change.TryLock() {
		return ContextSettings{}, store.Busy
	}
	defer state.change.Unlock()
	who := currentSettingsIdentity()
	s.alignSettings(who)
	if who.mode == "pending" {
		return s.updatePending(who, input)
	}
	if who.owner == "" {
		return ContextSettings{}, errors.New(who.issue)
	}
	owner := who.owner
	c, err := s.contextConfigFor(owner)
	if err != nil {
		return ContextSettings{}, errors.New(settingsIssue(err))
	}
	state.mu.Lock()
	expected := state.stamp + "." + c.version()
	state.mu.Unlock()
	if input.ExpectedRevision != expected || currentSettingsIdentity() != who {
		return ContextSettings{}, store.Conflict
	}
	if err = s.contextPatch(&c, input.Patch); err != nil {
		return ContextSettings{}, err
	}
	s.contextInvalidate()
	epoch := state.epoch.Load()
	if owner != "local" {
		ctx, cancel := store.ContextTimeout()
		defer cancel()
		db, e := s.contextStore(ctx)
		if e != nil || db.Owner != owner {
			if e == nil {
				return ContextSettings{}, store.Conflict
			}
			return ContextSettings{}, errors.New(settingsIssue(e))
		}
		body, _ := json.Marshal(c)
		row := m.ContextRecord{Kind: "settings", Status: "active", ID: "config", Revision: c.Revision, Body: string(body)}
		if e = db.Transaction(func(tx store.ContextStore) error {
			if currentSettingsIdentity() != who || state.epoch.Load() != epoch {
				return store.Conflict
			}
			if e := tx.Write(&row); e != nil {
				return e
			}
			if currentSettingsIdentity() != who || state.epoch.Load() != epoch {
				return store.Conflict
			}
			return nil
		}); e != nil {
			state.mu.Lock()
			state.initialized = false
			state.mu.Unlock()
			return ContextSettings{}, errors.New(settingsIssue(e))
		}
	}
	c.Revision++
	user, ok := s.gatewayUserID()
	state.mu.Lock()
	if !ok || user != owner || state.epoch.Load() != epoch || state.identity != who {
		state.initialized = false
		state.mu.Unlock()
		return ContextSettings{}, store.Conflict
	}
	state.config = c
	state.published = ""
	state.mu.Unlock()
	if s.configBusy.Load() {
		return ContextSettings{}, store.Conflict
	}
	if err = s.syncSettings(who, c); err != nil {
		return ContextSettings{}, errors.New(settingsIssue(err))
	}
	s.contextInvalidate()
	if currentSettingsIdentity() != who {
		return ContextSettings{}, store.Conflict
	}
	return s.GetContextSettings()
}
