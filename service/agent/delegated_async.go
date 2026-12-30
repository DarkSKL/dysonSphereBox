package agent

// 文件职责：路由工具委派拥有的后台种子任务回执及取消请求。
// 使用：MCP 任务登记和终态通知、工具子智能体等待结果；边界：按独立 MCP 会话和任务 ID 隔离，禁止转入玩家聊天自动续轮。

import (
	"context"
	"errors"
	"strings"
	"time"

	"DysonSphereBox/helper/agent/audit"
	agentMCP "DysonSphereBox/helper/agent/mcp"
)

// delegatedSessionID 职责：判断内部委派 MCP 会话标识；使用：通知路由；边界：实际授权仍须查询活动运行，前缀只用于阻止误入直聊。
func delegatedSessionID(id string) bool { return strings.HasPrefix(id, "delegated_session_") }

// trackDelegatedSeed 职责：关联创建的后台任务与内部运行；使用：任务归属登记后；边界：运行已结束时协作取消自己的种子任务，不能取消其他会话任务。
func (s *AgentService) trackDelegatedSeed(sessionID, groupID, taskID string) {
	if !delegatedSessionID(sessionID) {
		return
	}
	s.mu.Lock()
	run := s.delegatedRuns[sessionID]
	s.mu.Unlock()
	if run == nil || run.lease.TaskID != groupID {
		s.cancelDelegatedSeed(sessionID, taskID)
		return
	}
	run.asyncMu.Lock()
	if run.ownedSeeds == nil {
		run.ownedSeeds = make(map[string]struct{})
	}
	run.ownedSeeds[taskID] = struct{}{}
	canceled := run.ctx.Err() != nil
	run.asyncMu.Unlock()
	if canceled {
		s.cancelDelegatedSeed(sessionID, taskID)
	}
}

// cancelDelegatedSeed 职责：协作停止指定归属的种子任务；使用：取消或超时；边界：终态幂等，搜索任务仍可整理部分结果。
func (s *AgentService) cancelDelegatedSeed(sessionID, taskID string) {
	task, ok := s.seedTasks.get(taskID)
	if !ok || task.OwnerSessionID != sessionID {
		return
	}
	if _, changed := s.seedTasks.cancel(taskID); changed {
		s.emitSeedTaskUpdated(taskID)
		audit.RecordTaskCancel(sessionID, s.taskGroupOwner(taskID), taskID)
	}
}

// routeDelegatedTerminal 职责：将终态事件交给登记的工具运行；使用：统一 MCP 通知入口；边界：重复或运行已退出的内部通知不会唤醒玩家直聊。
func (s *AgentService) routeDelegatedTerminal(sessionID string, task agentMCP.TaskDetailed) bool {
	if !delegatedSessionID(sessionID) {
		return false
	}
	s.mu.Lock()
	run := s.delegatedRuns[sessionID]
	s.mu.Unlock()
	if run == nil {
		return true
	}
	run.asyncMu.Lock()
	if _, owned := run.ownedSeeds[task.TaskID]; owned {
		if run.terminalSeeds == nil {
			run.terminalSeeds = make(map[string]agentMCP.TaskDetailed)
		}
		if _, exists := run.terminalSeeds[task.TaskID]; !exists {
			run.terminalSeeds[task.TaskID] = task
		}
		select {
		case run.seedWake <- struct{}{}:
		default:
		}
	}
	run.asyncMu.Unlock()
	return true
}

// awaitDelegatedSeed 职责：等待经验证的后台任务终态；使用：工具子 Agent 收到任务句柄后；边界：订阅丢失时核对本地任务存储，权限撤销或取消立即停止自己的任务。
func (s *AgentService) awaitDelegatedSeed(ctx context.Context, run *delegatedRun, sessionID, taskID, toolName string) (string, bool, error) {
	run.asyncMu.Lock()
	_, owned := run.ownedSeeds[taskID]
	run.asyncMu.Unlock()
	if !owned || s.taskSessionOwner(taskID) != sessionID || s.taskGroupOwner(taskID) != run.lease.TaskID {
		return "", true, errors.New("后台任务归属不匹配")
	}
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			s.cancelDelegatedSeed(sessionID, taskID)
			return "", true, err
		}
		owner, valid := gameOwnerIdentity()
		_, allowed := s.delegatedPermission(ctx, owner, toolName)
		spec, exists := s.findToolSpec(toolName)
		visibility, visibilityErr := s.loadVisibilitySnapshot()
		if !valid || !allowed || !exists || visibilityErr != nil || !s.isToolAvailable(spec, visibility) {
			s.cancelDelegatedSeed(sessionID, taskID)
			return "", true, errors.New("后台任务来源工具权限已撤销")
		}
		run.asyncMu.Lock()
		terminal, found := run.terminalSeeds[taskID]
		run.asyncMu.Unlock()
		if !found {
			task, exists := s.seedTasks.get(taskID)
			if !exists || task.OwnerSessionID != sessionID {
				return "", true, errors.New("后台任务结果已失效")
			}
			if task.terminal() {
				terminal = task.toTaskDetailed()
				found = true
			}
		}
		if found {
			return taskNotificationContent(terminal), terminal.Status != agentMCP.TaskCompleted || terminal.ResultIsError, nil
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
		case <-run.seedWake:
		}
	}
}
