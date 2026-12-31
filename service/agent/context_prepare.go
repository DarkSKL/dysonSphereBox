package agent

// 文件职责：接入前台选择并限定一次基础回退。使用：模型请求准备。
// 边界：不二次消费结果缓存，不改变停用态提示、工具和协议。

import (
	"DysonSphereBox/agent/harness"
	"DysonSphereBox/agent/llm"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"
)

// build 职责：统一最终投影；使用：Prepare；边界：不复用失效视图。
func (t *contextTurn) build(ctx context.Context, round int, view harness.View, c *toolCatalog, messages []ChatMessage, prompt string) ([]llm.Message, []llm.ToolDef, error) {
	s := t.owner
	t.usage = harness.ContextBatch{}
	t.evidenceIndex = 0
	t.enhanced = false
	t.evidenceIndex = 0
	t.refs = nil
	t.revision = harness.ContextRevision{Registry: view.Version}
	c.enhanced = false
	running := s.runningGroups(t.scope.SessionID)
	if t.retrying {
		if !s.validContextScope(t.scope) {
			return nil, nil, context.Canceled
		}
		t.revision = t.capture(view.Version)
	}
	if !t.suspended && t.rt.HasSelector(t.scope.SessionID, view.Version) && s.validContextScope(t.scope) {
		t.revision = t.capture(view.Version)
		if t.prior != t.revision {
			clear(t.replay)
			clear(t.proofs)
		}
		who := currentSettingsIdentity()
		cfg, loadErr := s.contextConfigFor(t.scope.UserID)
		if loadErr != nil || who.owner != t.scope.UserID || s.syncSettings(who, cfg) != nil {
			t.suspended = true
			return t.build(ctx, round, view, c, messages, prompt)
		}
		if t.rt.Version() != view.Version || t.rt.ContextEpoch() != t.revision.Mount {
			return nil, nil, t.refreshOrStop()
		}
		flags := cfg.Flags
		if !anyContextFeature(flags) {
			t.suspended = true
			return t.build(ctx, round, view, c, messages, prompt)
		}
		t.prior = t.revision
		p := turnProjection{ranges: map[string][2]int{}, protected: map[string]bool{}, replay: t.replay, proofs: t.proofs}
		p.input = harness.ContextInput{Version: 1, Round: round, Scope: t.scope, Revision: t.revision, Explicit: c.selectedGroups(messages, t.scope.GroupID), Running: slices.Clone(running)}
		p.allowSingle = flags["dynamicTools"]
		p.adaptive = flags["adaptiveBudget"]
		p.softBytes = 26400
		p.input.Allowance.Soft = 6600
		if t.directory == nil || t.directory.input.Revision.Registry != view.Version || !t.directory.sameCatalog(view) {
			t.directory = &turnProjection{}
			t.directory.input.Revision.Registry = view.Version
			t.directory.projectCatalog(view)
		}
		p.candidates = t.directory.candidates
		if cfg.Flags["dynamicTools"] {
			for _, alias := range c.singles {
				if cap, ok := t.directory.byAlias[alias]; ok {
					p.input.Pinned = append(p.input.Pinned, cap.Name)
				}
			}
		}
		p.byAlias = t.directory.byAlias
		p.input.Candidates = t.directory.input.Candidates
		t.collectSignals(&p, view, flags)
		t.usage.Candidates = len(p.input.Candidates)
		history := s.projectedHistory(messages, prompt, view, t.provider, &p)
		if p.overflow {
			return nil, nil, errors.New("protected_overflow：必留目标或未决回执超出历史限制，请收窄目标")
		}
		c.all = s.modelTools(view)
		p.original = c.visible(messages, t.scope.GroupID, running...)
		c.enhanced = true
		base := c.visible(messages, t.scope.GroupID, running...)
		if p.adaptive {
			fixed := 0
			if p.offset > 0 {
				raw, _ := json.Marshal(history[:p.offset])
				fixed = len(raw)
			}
			for _, d := range base {
				if d.Name == "load_tools" {
					fixed += llm.DefinitionBytes([]llm.ToolDef{d})
					break
				}
			}
			// 诊断按真实序列化体积计算，估算不能设置模型窗口。
			p.input.Allowance.Soft = max(1, (p.softBytes-fixed)/4)
		}
		start := time.Now()
		enhanced, tools, ok := t.apply(ctx, &p, view, history, base)
		t.usage.SelectionMs = time.Since(start).Milliseconds()
		if ok {
			t.enhanced = true
			c.enhanced = p.dynamic
			return enhanced, tools, nil
		}
		t.suspended = true
		c.enhanced = false
		if err := s.refreshPolicy(t.rt); err != nil {
			return nil, nil, err
		}
		if !t.current() {
			return nil, nil, t.refreshOrStop()
		}
	}
	clean := baselineView(view)
	if t.directory != nil || c.all == nil || len(clean.Capabilities) != len(view.Capabilities) {
		c.all = s.modelTools(clean)
	}
	return s.historyFor(messages, prompt, clean, t.provider), c.visible(messages, t.scope.GroupID, running...), nil
}

// observedResult 职责：转译宿主终态；使用：完整业务回填后；边界：仅传标识、分类和脱敏小结。
func (t *contextTurn) observedResult(out toolOutcome, id, status string, failed, reused bool, args []byte) harness.ContextResult {
	r := harness.ContextResult{CallID: id, Capability: out.cap.Name, Status: "unknown", Reused: reused}
	switch {
	case failed:
		r.Status = "failed"
	case status == "partial":
		r.Status = "partial"
	case status == "pending" || status == "approval_required" || status == "running":
		r.Status = "pending"
	case status == "done" && out.invoked && !reused && (out.cap.Kind != harness.GameAction || out.receiptStatus == "applied" || out.receiptStatus == "satisfied"):
		r.Status = "success"
		r.Success = true
	}
	r.Summary = r.Status
	r.Kind = out.cap.Kind
	if t.directory != nil {
		for _, item := range t.directory.input.Candidates {
			if item.ID == out.cap.Name {
				r.Fingerprint = item.Fingerprint
				r.Fields = observedFields(item.Fields, args)
				break
			}
		}
	}
	return r
}

// anyContextFeature 职责：判断前台有效选项；使用：构建目录之前；边界：独立学习开关不能唤醒前台。
func anyContextFeature(flags map[string]bool) bool {
	for key, on := range flags {
		if on && !(contextConfig{}).learner(key) {
			return true
		}
	}
	return false
}

// redactedToolValue 职责：避免记忆原文进入工具审计；使用：主控日志；边界：不改变模型回执和执行状态。
func redactedToolValue(v harness.View, name, original string) string {
	if slices.ContainsFunc(v.Capabilities, func(c harness.Capability) bool { return c.Kind == harness.ContextMemory && c.ToolName == name }) {
		return "[会话管理内容已隐藏]"
	}
	return original
}
