package agent

// 文件职责：隔离设置页可用性、内存预览与帐号私有资料。
// 使用：读写快照前捕获本地账号状态，返回前再次比较。
// 边界：无验证请求，不替代网关身份，不用临时配置借用模型。

import (
	"DysonSphereBox/agent/store"
	systemAPI "DysonSphereBox/apiDefinition/system"
	accounts "DysonSphereBox/helper/system/account"
	"context"
	"errors"
	"github.com/google/uuid"
	"maps"
)

// settingsIdentity 职责：标识当前内存设置域；使用：仅限内部快照；边界：不持有凭据、不通过绑定输出。
type settingsIdentity struct {
	mode, issue               string
	owner, generation, server string
}

// settingsForSession 职责：从一次会话读数区分可用模式；使用：管理界面；边界：待验证没有真实资料所有者。
func settingsForSession(st systemAPI.AccountSessionState) settingsIdentity {
	a := settingsIdentity{generation: st.Generation, server: st.ServerKey}
	switch {
	case !st.Ready:
		a.mode, a.issue = "unavailable", "CONTEXT_INITIALIZING"
	case !st.Authenticated:
		a.mode, a.owner = "local", "local"
	case st.NeedChangePassword:
		a.mode, a.issue = "pending", "ACCOUNT_PASSWORD_REQUIRED"
	default:
		if id, valid := verifiedGatewayUser(st); valid {
			a.mode, a.owner = "verified", id
		} else {
			a.mode, a.issue = "pending", "ACCOUNT_PENDING"
		}
	}
	return a
}

// currentSettingsIdentity 职责：捕获真实会话；使用：每次设置操作；边界：不触发远端验证。
func currentSettingsIdentity() settingsIdentity { return settingsForSession(accounts.SessionState()) }

// alignSettings 职责：切换工作区时撤销旧投影；使用：含匿名和待验证过渡；边界：清理回调不在锁内执行。
func (s *AgentService) alignSettings(who settingsIdentity) {
	a := &s.contextHost
	a.mu.Lock()
	if a.identity == who && a.stamp != "" {
		a.mu.Unlock()
		return
	}
	prior := a.stamp != ""
	a.identity = who
	a.stamp = uuid.NewString()
	a.initialized = false
	a.owner, a.published = "", ""
	a.recentID, a.recentState = "", ""
	a.requests = nil
	a.failed.Store(false)
	a.config = contextConfig{}
	a.temporary = contextConfig{}
	if who.mode == "pending" {
		a.temporary.defaults()
	}
	a.mu.Unlock()
	if prior {
		s.contextInvalidate()
	}
}

// settingsIssue 职责：区分可重取状态和存储错误；使用：只暴露固定原因；边界：不回传 SQLite 路径或原文。
func settingsIssue(err error) string {
	switch {
	case errors.Is(err, store.Conflict):
		return store.Conflict.Error()
	case errors.Is(err, store.Busy):
		return store.Busy.Error()
	case err != nil && err.Error() == "STORE_ERROR":
		return "STORE_ERROR"
	case errors.Is(err, store.Unavailable), errors.Is(err, context.Canceled):
		return "CONTEXT_INITIALIZING"
	case errors.Is(err, errSettingsInvalid):
		return "SETTINGS_INVALID"
	case errors.Is(err, errPluginUnavailable):
		return "PLUGIN_UNAVAILABLE"
	case errors.Is(err, context.DeadlineExceeded):
		return "TIMEOUT"
	default:
		return "STORE_ERROR"
	}
}

// safeContextSettings 职责：构建不可用时的空白设置；使用：未就绪或设置失败；边界：不合并历史缓存。
func (s *AgentService) safeContextSettings(who settingsIdentity, issue string) ContextSettings {
	notices := map[string]string{
		"ACCOUNT_PENDING":           "账号服务暂不可用，当前身份待验证。临时偏好不保存，验证后恢复账号设置。",
		"ACCOUNT_PASSWORD_REQUIRED": "账号需要修改密码。临时偏好不保存，验证后恢复账号设置。",
		"CONTEXT_INITIALIZING":      "账号或设置存储正在初始化，请稍后重新读取。",
		"STORE_ERROR":               "设置存储读取失败，暂时不能保存，请重试。",
		"SETTINGS_INVALID":          "当前版本无法解析已保存的设置，原有配置已保留。",
		"TIMEOUT":                   "设置读取超时，请重新读取。",
		"PLUGIN_UNAVAILABLE":        "插件挂载或刷新失败，请检查插件状态后重试。",
		"REVISION_CONFLICT":         "账号或设置版本发生变化，请重新读取。",
		"BUSY":                      "设置正在变更，稍后可重新读取。"}
	msg := notices[issue]
	if msg == "" {
		msg = "设置暂不可用，请重新读取。"
	}
	c := contextConfig{}
	c.defaults()
	out := ContextSettings{AccessMode: "unavailable", ReadOnly: true, Issue: issue, Notice: msg, LearnerReason: msg, Features: map[string]ContextFeature{}}
	for k, v := range c.Flags {
		out.Features[k] = ContextFeature{Requested: v, Reason: msg}
	}
	return out
}

// pendingSettings 职责：显示当前待核验代次的暂存选择；使用：设置页；边界：任何开关均不宣称生效。
func (s *AgentService) pendingSettings(who settingsIdentity) ContextSettings {
	out := s.safeContextSettings(who, who.issue)
	a := &s.contextHost
	a.mu.Lock()
	defer a.mu.Unlock()
	if who != a.identity {
		return out
	}
	out.AccessMode, out.Temporary, out.ReadOnly = "pending", true, false
	out.Revision = a.stamp + "." + a.temporary.version()
	for key, v := range a.temporary.Flags {
		if !pendingPreference(key) {
			v = false
		}
		out.Features[key] = ContextFeature{Requested: v, Reason: "仅暂存偏好，账号验证前不生效"}
	}
	return out
}

// updatePending 职责：代次内原子修改前台期望；使用：待核验页面；边界：不调用持久化、挂载或授权。
func (s *AgentService) updatePending(who settingsIdentity, in ContextUpdate) (ContextSettings, error) {
	a := &s.contextHost
	a.mu.Lock()
	if a.identity != who || in.ExpectedRevision != a.stamp+"."+a.temporary.version() {
		a.mu.Unlock()
		return ContextSettings{}, store.Conflict
	}
	c := a.temporary
	c.Flags = maps.Clone(c.Flags)
	a.mu.Unlock()
	for key := range in.Patch {
		if !pendingPreference(key) {
			return ContextSettings{}, errors.New(who.issue)
		}
	}
	if err := s.contextPatch(&c, in.Patch); err != nil {
		return ContextSettings{}, err
	}
	if currentSettingsIdentity() != who {
		return ContextSettings{}, store.Conflict
	}
	a.mu.Lock()
	if a.identity != who || in.ExpectedRevision != a.stamp+"."+a.temporary.version() {
		a.mu.Unlock()
		return ContextSettings{}, store.Conflict
	}
	c.Revision++
	a.temporary = c
	a.mu.Unlock()
	if currentSettingsIdentity() != who {
		return ContextSettings{}, store.Conflict
	}
	return s.pendingSettings(who), nil
}

// pendingPreference 职责：与界面共用相同的有限前台选项；使用：仅未核验设置；边界：未声明、持久化、学习或模型项目一律不接受。
func pendingPreference(key string) bool {
	switch key {
	case "workingMemory", "autoManage", "agentManage", "sharedContext", "perception", "dynamicTools", "skillSelection", "historySearch", "localRecall", "compression", "adaptiveBudget", "diagnostics":
		return true
	}
	return false
}
