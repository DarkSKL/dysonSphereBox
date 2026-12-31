package coordinator

// 文件职责：限制每个会话的只读并发并归档证据。
// 使用：Fast 指定一个已授权的查询及参数。边界：无写工具、无二次分派、无外部长驻任务，不持有原始 Handler。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"DysonSphereBox/agent/harness"
	"DysonSphereBox/agent/toolkit"
)

// workerInput 职责：绑定一个动态只读工具；使用：参数由目标工具 Schema 再次校验；边界：不接受用户、会话或权限参数。
type workerInput struct {
	Capability string          `json:"capability"` // 在授权目录内查找的真名或别名。
	Arguments  json.RawMessage `json:"arguments"`  // 由目标能力的输入契约复核。
}

// readTarget 职责：从策略过滤后的快照提取只读目标；使用：按真名或唯一模型别名匹配；边界：类别为硬门槛，伪造 ReadOnly 标记不能解锁写能力。
func readTarget(v harness.View, name string) (string, bool) {
	for _, c := range v.Capabilities {
		if !v.Enabled[c.Name] || !c.BackgroundReadable() || name != c.Name && name != c.ToolName {
			continue
		}
		return c.Name, true
	}
	return "", false
}

// dispatch 职责：非阻塞申请会话只读槽位；使用：最多并发三项；边界：超额直接拒绝，不堆积等待协程。
func (p *Plugin) dispatch(parent context.Context, q harness.InvokeRequest, in workerInput) (string, error) {
	view := p.rt.ViewFor(q.SessionID)
	name, ok := readTarget(view, strings.TrimSpace(in.Capability))
	if !ok || view.Version != q.RegistryVersion {
		return "", errors.New("只读工作不能使用该工具")
	}
	s := p.Sessions
	s.mu.Lock()
	sc, active, err := s.readyLocked(q.SessionID, workerTool, q.RegistryVersion)
	if err != nil || active != p || parent.Err() != nil {
		s.mu.Unlock()
		return "", errors.New("调度已取消或会话不可用")
	}
	count := 0
	for j := range sc.jobs {
		if !j.global {
			count++
		}
	}
	if count >= 3 {
		s.mu.Unlock()
		return "", errors.New("当前会话的三个只读工作槽均已占用")
	}
	ctx, cancel := context.WithTimeout(p.ctx, 30*time.Second)
	j := &job{cancel: cancel, done: make(chan struct{})}
	sc.jobs[j] = struct{}{}
	sc.registry = view.Version
	epoch := sc.board.PlanEpoch
	s.mu.Unlock()
	q.CapabilityName, q.Arguments, q.BackgroundRead = name, bytes.Clone(in.Arguments), true
	go func() {
		defer s.release(sc, j)
		evidence := p.observe(ctx, q)
		s.mu.Lock()
		b := &sc.board
		if ctx.Err() != nil || s.plugin != p || s.items[q.SessionID] != sc || s.active != q.SessionID || !b.Enabled || epoch != b.PlanEpoch || p.rt.Version() != q.RegistryVersion {
			s.mu.Unlock()
			return
		}
		b.Evidence = append(b.Evidence, evidence)
		b.Evidence = b.Evidence[max(0, len(b.Evidence)-12):]
		next := b.changed()
		s.mu.Unlock()
		if p.Publish != nil {
			p.Publish(next)
		}
	}()
	return "只读工作已受理，结果将写入当前会话黑板", nil
}

// observe 职责：经内核和原目录版本执行单次查询；使用：仅归档摘要；边界：错误不回显原参数或连接信息，蓝图正文不进入黑板。
func (p *Plugin) observe(ctx context.Context, q harness.InvokeRequest) (e BlackboardEvidence) {
	e = BlackboardEvidence{Capability: q.CapabilityName, Summary: "只读查询未成功"}
	defer func() { _ = recover(); e.ObservedAt = time.Now().UnixMilli() }()
	result := p.rt.Invoke(ctx, q)
	if result.Err != nil || result.Failure != nil {
		return e
	}
	view := p.rt.ViewFor(q.SessionID)
	if view.Version != q.RegistryVersion {
		return e
	}
	for _, c := range view.Capabilities {
		if c.Name != q.CapabilityName || (c.Kind != harness.GameQuery && c.Kind != harness.GameStream) {
			continue
		}
		data, _ := result.Value.(map[string]any)
		outcome := toolkit.QueryOutcome(c, data)
		e.Summary = outcome.Status + " " + outcome.Conclusion
		if toolkit.BuiltinGame(c) {
			if reason, ok := data["reason"].(string); ok && len(reason) <= 48 && !strings.ContainsFunc(reason, func(r rune) bool { return !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_') }) {
				e.Summary += " " + reason
			}
		}
		return e
	}
	data, err := json.Marshal(result.Value)
	if err != nil {
		return e
	}
	if bytes.Contains(data, []byte("BLUEPRINT:")) {
		e.Summary = "查询包含蓝图，仅保留结果类型"
		return e
	}
	e.Summary, _ = toolkit.TruncateBytes(string(data), 512, "…")
	return e
}
