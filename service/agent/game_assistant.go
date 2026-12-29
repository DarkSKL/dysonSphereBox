package agent

// 文件职责：提供游戏助手独立规划对话的 Wails 入口与运行生命周期。
// 使用：主控的游戏助手页面提交目标、读取快照、停止本次规划及创建新目标。
// 边界：P1 仅进行文本规划，使用共享模型连接和独立对话上下文；后续由任务注册器接入授权工具和真实世界状态。

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/core"
	"DysonSphereBox/helper/agent/audit"
	"DysonSphereBox/helper/agent/llm"
	agentRuntime "DysonSphereBox/helper/agent/runtime"
	"DysonSphereBox/helper/system/account"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// gamePlanningPrompt 职责：限定游戏助手的初始规划职责；使用：每次模型请求的系统消息；边界：现场事实仅来自玩家陈述，不能声称已完成真实游戏动作。
const gamePlanningPrompt = `你是戴森球计划的游戏助手，负责理解玩家的游戏目标，将目标拆为可验证的阶段、前置条件和任务，并说明下一步需要的现场事实。当前处于规划原型阶段，你只能进行文字分析，没有游戏状态读取、游戏操作和工具委派能力。请区分玩家已提供的事实与假设，不能声称已经连接存档、执行任务或建造完成。使用中文，优先给出具体的阶段目标、依赖及验收条件；对普通游戏问题直接回答。`

// GameAssistantSnapshot 职责：描述当前游戏助手规划会话；使用：前端仓库回读状态和消息；边界：会话为进程内原型，模型信息不含密钥。
type GameAssistantSnapshot struct {
	// ID 职责：会话标识；使用：关联规划日志；边界：首次提交目标时创建。
	ID string `json:"id"`
	// Running 职责：是否正在规划；使用：控制发送与停止；边界：取消请求后等待退出期间仍为 true。
	Running bool `json:"running"`
	// Status 职责：当前规划状态；使用：页面展示；边界：状态不代表真实游戏任务进度。
	Status string `json:"status"`
	// Messages 职责：规划对话消息；使用：页面渲染；边界：不进入工具助手聊天历史。
	Messages []ChatMessage `json:"messages"`
	// Configured 职责：共享模型是否配置；使用：提示玩家配置模型；边界：不代表网络连接已验证。
	Configured bool `json:"configured"`
	// Model 职责：当前共享模型名；使用：页面展示；边界：模型配置改动在下一次运行生效。
	Model string `json:"model"`
}

// GameAssistantService 职责：管理游戏助手自身的规划会话和取消上下文；使用：Agent 服务组与前端独立入口；边界：不占用 AgentService.runningID，不注册 MCP 权限身份。
type GameAssistantService struct {
	// shared 职责：引用工具助手共享模型基础设施；使用：运行时借用模型；边界：注册后保持同一实例。
	shared   *AgentService
	mu       sync.Mutex
	id       string
	status   string
	messages []ChatMessage
	cancel   context.CancelFunc
	done     chan struct{}
	closed   bool
}

// GetSnapshot 职责：返回游戏助手快照；使用：独立页面首次进入与更新事件；边界：复制消息，注册和读取不会启动模型或游戏桥。
func (g *GameAssistantService) GetSnapshot() GameAssistantSnapshot {
	result := GameAssistantSnapshot{Status: agentConstant.StatusIdle, Messages: []ChatMessage{}}
	if g.shared != nil {
		g.shared.configMu.Lock()
		cfg := g.shared.llmConfig()
		g.shared.configMu.Unlock()
		result.Configured = strings.TrimSpace(cfg.BaseURL) != "" && strings.TrimSpace(cfg.Model) != ""
		result.Model = cfg.Model
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	result.ID = g.id
	result.Running = g.done != nil
	if g.status != "" {
		result.Status = g.status
	}
	result.Messages = append(result.Messages, g.messages...)
	return result
}

// SendMessage 职责：追加玩家需求并异步执行独立规划；使用：游戏助手输入区；边界：每个游戏助手会话最多一个运行，模型未配置或账号未登录时拒绝发送。
func (g *GameAssistantService) SendMessage(text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("消息内容不能为空")
	}
	if len([]rune(text)) > 4000 {
		return errors.New("消息内容过长，请控制在 4000 字以内")
	}
	if g.shared == nil {
		return errors.New("游戏助手尚未初始化")
	}
	if g.shared.activeProvider() == agentConstant.AccountProvider && !account.SessionState().Authenticated {
		return errors.New("请先登录 DysonSphereBox 账号")
	}
	if !g.shared.configured() {
		return errors.New("请先在工具助手中配置模型连接")
	}

	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return errors.New("游戏助手正在关闭")
	}
	if g.done != nil {
		g.mu.Unlock()
		return errors.New("当前规划正在运行，请等待完成或先停止")
	}
	if g.id == "" {
		g.id = g.shared.nextID("game_assistant")
	}
	id := g.id
	groupID := g.shared.nextID("game_group")
	message := ChatMessage{ID: g.shared.nextID("game_message"), Role: "user", Kind: "user", GroupID: groupID, Content: text, Status: "done", CreatedAt: time.Now().UnixMilli()}
	g.appendLocked(message)
	history := g.historyLocked()
	ctx, cancel := context.WithCancel(context.Background())
	g.cancel = cancel
	g.done = make(chan struct{})
	g.status = agentConstant.StatusThinking
	g.mu.Unlock()
	g.emitUpdated()
	go g.run(ctx, id, groupID, message, history)
	return nil
}

// Stop 职责：请求停止本次模型规划；使用：前端停止按钮；边界：幂等且仅取消游戏助手运行，保留历史与结果。
func (g *GameAssistantService) Stop() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.cancel != nil {
		g.cancel()
	}
}

// ResetConversation 职责：清空当前原型规划并开启新目标；使用：前端新目标操作；边界：运行未退出时拒绝，历史不从工具助手删除。
func (g *GameAssistantService) ResetConversation() error {
	g.mu.Lock()
	if g.closed || g.done != nil {
		g.mu.Unlock()
		return errors.New("请等待当前规划停止后再创建新目标")
	}
	g.id = ""
	g.messages = nil
	g.status = agentConstant.StatusIdle
	g.mu.Unlock()
	g.emitUpdated()
	return nil
}

// appendLocked 职责：追加并裁剪原型会话消息；使用：持有 g.mu 时调用；边界：仅内存保存，沿用既有消息条数上限。
func (g *GameAssistantService) appendLocked(message ChatMessage) {
	g.messages = append(g.messages, message)
	if len(g.messages) > agentConstant.DefaultMaxMessages {
		g.messages = g.messages[len(g.messages)-agentConstant.DefaultMaxMessages:]
	}
}

// historyLocked 职责：生成独立规划模型历史；使用：提交消息后持锁调用；边界：跳过失败及取消提示，始终保留系统提示词和最新用户消息。
func (g *GameAssistantService) historyLocked() []llm.Message {
	const maxHistoryChars = 100000
	history := make([]llm.Message, 0, len(g.messages)+1)
	total := 0
	start := len(g.messages)
	for i := len(g.messages) - 1; i >= 0; i-- {
		message := g.messages[i]
		if message.Status != "done" {
			continue
		}
		total += len([]rune(message.Content)) + 32
		if total > maxHistoryChars {
			break
		}
		start = i
	}
	history = append(history, llm.Message{Role: "system", Content: gamePlanningPrompt})
	for _, message := range g.messages[start:] {
		if message.Status == "done" {
			history = append(history, llm.Message{Role: message.Role, Content: message.Content})
		}
	}
	return history
}

// run 职责：使用共享模型执行器完成本次规划并回填所属对话；使用：SendMessage 的独立 goroutine；边界：不给模型任何工具，仅处理文本回复和失败状态。
func (g *GameAssistantService) run(ctx context.Context, id, groupID string, user ChatMessage, history []llm.Message) {
	defer g.finishRun()
	audit.RecordUserInput(id, groupID, user.ID, user.Content)
	cfg, release, err := g.shared.acquireRunModel(ctx)
	content := ""
	if err == nil {
		defer release()
		err = agentRuntime.Run(ctx, cfg, 1, agentRuntime.Callbacks{
			Prepare: func(int) (agentRuntime.Request, error) { return agentRuntime.Request{History: history}, nil },
			BeforeComplete: func(round int, request agentRuntime.Request) {
				audit.RecordLLMRequest(id, groupID, round, cfg.Model, gamePlanningPrompt, request.History, request.Tools)
			},
			Handle: func(round int, response agentRuntime.Response) (bool, error) {
				trace := response.Trace
				if response.Err != nil {
					audit.RecordAPIError(id, groupID, round, cfg.Model, trace.Endpoint, trace.HTTPStatus, trace.DurationMs, response.Err.Error())
					return false, response.Err
				}
				if trace.Phase == llm.TracePhaseResponse && trace.HTTPStatus >= 200 && trace.HTTPStatus < 300 {
					audit.RecordAPIResponse(id, groupID, round, cfg.Model, trace.Endpoint, trace.HTTPStatus, trace.DurationMs)
				}
				if len(response.Message.ToolCalls) > 0 {
					return false, errors.New("模型返回了当前规划阶段不可用的工具调用")
				}
				content = strings.TrimSpace(response.Message.Content)
				if content == "" {
					return false, errors.New("模型没有返回规划内容")
				}
				return false, nil
			},
		})
	}
	g.mu.Lock()
	message := ChatMessage{ID: g.shared.nextID("game_message"), Role: "assistant", Kind: "final", GroupID: groupID, CreatedAt: time.Now().UnixMilli()}
	switch {
	case ctx.Err() != nil:
		message.Content, message.Status = "已停止本次规划。", "canceled"
		g.status = agentConstant.StatusIdle
	case err != nil:
		message.Content, message.Status, message.IsError = "规划失败："+err.Error(), "error", true
		g.status = agentConstant.StatusError
	default:
		message.Content, message.Status = content, "done"
		g.status = agentConstant.StatusIdle
	}
	g.appendLocked(message)
	g.mu.Unlock()
	switch message.Status {
	case "canceled":
		audit.RecordCanceled(id, groupID)
	case "error":
		audit.RecordRunFailed(id, groupID, message.Content)
	default:
		audit.RecordAssistantResponse(id, groupID, message.ID, cfg.Model, content, 1)
	}
}

// finishRun 职责：释放独立运行槽位并通知前端；使用：运行 goroutine 退出时调用；边界：同一服务只允许一个活动运行，后续提交不会复用旧取消上下文。
func (g *GameAssistantService) finishRun() {
	g.mu.Lock()
	g.cancel()
	g.cancel = nil
	close(g.done)
	g.done = nil
	g.mu.Unlock()
	g.emitUpdated()
}

// emitUpdated 职责：通知游戏助手快照发生变化；使用：提交及规划退出后；边界：仅发送失效信号，不复用工具助手会话事件。
func (g *GameAssistantService) emitUpdated() {
	if core.GLOBAL.RuntimeContext != nil {
		runtime.EventsEmit(core.GLOBAL.RuntimeContext, agentConstant.EventGameAssistantUpdated)
	}
}

// shutdown 职责：停止游戏助手并关闭后续提交；使用：服务组退出时先于共享 AgentService；边界：等待当前运行退出，超时后继续释放共享基础设施。
func (g *GameAssistantService) shutdown() {
	g.mu.Lock()
	g.closed = true
	if g.cancel != nil {
		g.cancel()
	}
	done := g.done
	g.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}
}
