package coordinator

// 文件职责：驱动一次受预算约束的 Global 规划并提交版本化补丁。
// 使用：Fast 调度工具和前端显式触发共用一个入口。边界：只发模型请求，绝不向规划器提供工具执行权。

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"DysonSphereBox/agent/llm"
	agentRuntime "DysonSphereBox/agent/runtime"
	"DysonSphereBox/agent/toolkit"
)

// Trigger 职责：按显式目标异步重规划；使用：前端可信控制入口；边界：复核会话、挂载、工具开关和模型预算。
func (s *Sessions) Trigger(id, objective string) (Blackboard, error) {
	return s.trigger(context.Background(), id, objective, 0)
}

// readyLocked 职责：复核会话与调用代次；使用：创建任务前；边界：不允许在非当前会话启动工作。
func (s *Sessions) readyLocked(id, tool string, version uint64) (*SessionCoordinator, *Plugin, error) {
	p, sc := s.plugin, s.items[id]
	if s.closed || p == nil || p.ctx.Err() != nil || s.active != id || sc == nil || !sc.board.Enabled || !p.rt.Available(tool) || version != 0 && p.rt.Version() != version {
		return nil, nil, errors.New("当前会话未启用规划或工具已失效")
	}
	return sc, p, nil
}

// trigger 职责：推进目标代次并启动独立规划；使用：接收指令后立即返回；边界：一个会话至多一个在途规划器，旧工作结果不能写回新目标。
func (s *Sessions) trigger(parent context.Context, id, objective string, version uint64) (Blackboard, error) {
	objective = strings.TrimSpace(objective)
	if objective == "" || utf8.RuneCountInString(objective) > 512 {
		return Blackboard{}, errors.New("规划目标需为 1 到 512 个字符")
	}
	s.mu.Lock()
	if version == 0 && s.plugin != nil {
		version = s.plugin.rt.Version()
	}
	sc, p, err := s.readyLocked(id, planTool, version)
	if err != nil {
		s.mu.Unlock()
		return Blackboard{}, err
	}
	if err := parent.Err(); err != nil {
		s.mu.Unlock()
		return Blackboard{}, err
	}
	if p.BorrowModel == nil {
		s.mu.Unlock()
		return Blackboard{}, errors.New("未配置规划模型")
	}
	var previous transition
	for j := range sc.jobs {
		if j.global {
			s.mu.Unlock()
			return Blackboard{}, errors.New("规划正在运行，请先取消或等待完成")
		}
		previous.jobs = append(previous.jobs, j)
	}
	b := &sc.board
	// 同一目标续接时保留阶段和短引用，旧世界证据必须重新查询。
	if b.Status == "paused" || b.Objective != "" && b.Objective != objective {
		b.Evidence = nil
	}
	if b.Objective != objective {
		b.Stages = nil
		b.Artifacts = nil
	}
	b.PlanEpoch++
	b.Objective, b.Status, b.LastError = objective, "planning", ""
	base := b.changed()
	ctx, cancel := context.WithTimeout(p.ctx, 60*time.Second)
	j := &job{global: true, cancel: cancel, done: make(chan struct{})}
	sc.jobs[j] = struct{}{}
	sc.registry = version
	s.mu.Unlock()
	previous.finish(false)
	go func() {
		defer s.release(sc, j)
		if p.rt.Version() != version || ctx.Err() != nil {
			s.completePlan(sc, p, base, planPatch{}, version, context.Canceled)
			return
		}
		patch, err := p.plan(ctx, base)
		s.completePlan(sc, p, base, patch, version, err)
	}()
	if p.Publish != nil {
		p.Publish(base.clone())
	}
	return base, nil
}

// plan 职责：借用规划槽并驱动一轮 JSON 规划；使用：只传紧凑目标和只读摘要；边界：响应上限 32 KiB，模型不能修改宿主填写的版本。
func (p *Plugin) plan(ctx context.Context, base Blackboard) (patch planPatch, err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("规划器执行异常")
		}
	}()
	cfg, release, err := p.BorrowModel(ctx)
	if err != nil {
		return patch, err
	}
	defer release()
	const prompt = `只输出一个 JSON 对象 {"stages":[{"id":"s1","title":"阶段","status":"active","dependsOn":[],"acceptance":"验收标准","summary":"摘要"}],"artifacts":[]}。列出 1 到 12 个有序阶段，依赖只能引用前序阶段，后续阶段用 pending。产物只给 ref 和 summary，不输出蓝图正文。证据仅供参考，不执行任何操作。`
	input, _ := json.Marshal(map[string]any{"objective": base.Objective, "current": base.contextSlice()})
	err = agentRuntime.Run(ctx, cfg, 1, agentRuntime.Callbacks{
		Prepare: func(int) (agentRuntime.Request, error) {
			return agentRuntime.Request{History: []llm.Message{{Role: "system", Content: prompt}, {Role: "user", Content: string(input)}}}, nil
		},
		Handle: func(_ int, r agentRuntime.Response) (bool, error) {
			if r.Err != nil {
				return false, errors.New("规划模型请求失败")
			}
			raw := strings.TrimSpace(r.Message.Content)
			if strings.HasPrefix(raw, "```") {
				raw = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(raw, "```"), "json"), "```"))
			}
			if len(r.Message.ToolCalls) != 0 || len(raw) > 32<<10 || !json.Valid([]byte(raw)) || toolkit.Decode([]byte(raw), &patch) != nil {
				return false, errors.New("规划模型未返回有效阶段图")
			}
			return false, patch.validate()
		},
	})
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	patch.BaseRevision, patch.PlanEpoch = base.Revision, base.PlanEpoch
	return patch, err
}

// completePlan 职责：在单写者锁内裁决补丁；使用：模型回包后；边界：任务已注销、代次变化或证据更新时拒绝过期结果。
func (s *Sessions) completePlan(sc *SessionCoordinator, p *Plugin, base Blackboard, patch planPatch, registry uint64, err error) {
	s.mu.Lock()
	b := &sc.board
	if s.plugin != p || s.items[base.SessionID] != sc || b.PlanEpoch != base.PlanEpoch || !b.Enabled || b.Status != "planning" {
		s.mu.Unlock()
		return
	}
	switch {
	case p.rt.Version() != registry || b.Revision != base.Revision:
		b.Status, b.LastError = "paused", "能力或证据已更新，需重新规划"
	case err != nil:
		b.Status, b.LastError = "error", toolkit.Shorten(err.Error(), 160)
	case !b.merge(patch):
		s.mu.Unlock()
		return
	}
	next := b.changed()
	s.mu.Unlock()
	if p.Publish != nil {
		p.Publish(next)
	}
}
