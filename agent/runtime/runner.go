package runtime

// 文件职责：驱动独立的多轮模型推理与工具续轮。
// 使用：各会话通过回调提供本轮上下文、工具范围和结果接收方。
// 边界：不依赖聊天会话、数据库、Wails 或 工具权限策略，不共享运行内的推理状态。

import (
	"context"
	"errors"
	"fmt"

	"DysonSphereBox/agent/llm"
)

// Request 职责：描述单轮模型输入；使用：由调用方按当前会话和授权构造；边界：每轮重新生成。
type Request struct {
	Validate func(context.Context, []llm.Message, []llm.ToolDef) error // 协议补齐后、发送前复核。
	// History 职责：模型消息；使用：构造推理请求；边界：执行器复制后补充运行内推理内容。
	History []llm.Message
	// Tools 职责：当前可发现的工具；使用：模型选择工具；边界：实际执行仍须由调用方鉴权。
	Tools []llm.ToolDef
	// Stream 职责：接收本轮增量回复；使用：交互会话按轮设置；边界：为空时发送非流式请求。
	Stream llm.StreamObserver
}

// Response 职责：描述单轮模型结果；使用：结果接收方记录审计并处理回复；边界：错误时 Message 不可用。
type Response struct {
	// Message 职责：模型回复；使用：处理最终文本或工具调用；边界：仅请求成功时有效。
	Message llm.Message
	// Trace 职责：请求诊断；使用：审计；边界：不含请求头或密钥。
	Trace llm.TraceEvent
	// Err 职责：模型请求错误；使用：记录失败；边界：取消由 Run 统一返回。
	Err error
}

// Callbacks 职责：连接模型执行器与业务运行上下文；使用：每次 Run 提供独立实例；边界：回调同步执行，权限与持久化由调用方负责。
type Callbacks struct {
	// Prepare 职责：准备本轮历史和授权工具；使用：每次模型调用前；边界：返回错误即停止。
	Prepare func(round int) (Request, error)
	// BeforeComplete 职责：观察实际模型输入；使用：可选审计回调；边界：只读访问请求。
	BeforeComplete func(round int, request Request)
	// Handle 职责：接收模型响应并执行本轮业务操作；使用：返回是否需要续轮及处理错误；边界：模型错误和无工具的最终回复不会续轮。
	Handle func(round int, response Response) (bool, error)
}

// ErrRefreshProjection 职责：标识待重建视图；使用：首个请求发包之前；边界：只准备一次基础视图，绝不重发。
var ErrRefreshProjection = errors.New("本次发送前需要重建授权视图")

// ErrToolRoundLimit 职责：标记轮数耗尽；使用：宿主本地收尾；边界：不追加模型请求。
var ErrToolRoundLimit = errors.New("工具调用轮数超过上限")

// Run 职责：执行有界模型循环并保留同次运行的 DeepSeek 工具续轮推理内容。
// 使用：每个独立 Agent 运行传入配置、取消上下文和回调；边界：调用方不得并发复用有状态的回调，工具调用及结果落库由 Handle 完成。
// 逻辑流：准备上下文 => 请求模型 => 接收回复与工具结果 => 按需续轮，取消或超过预算时返回错误。
func Run(ctx context.Context, cfg llm.Config, maxRounds int, callbacks Callbacks) error {
	if maxRounds <= 0 || callbacks.Prepare == nil || callbacks.Handle == nil {
		return errors.New("模型执行参数无效")
	}
	client := llm.NewClient(cfg)
	reasoningByCall := make(map[string]string)
	for round := 1; round <= maxRounds; round++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		var request Request
		for attempt := 0; attempt < 2; attempt++ {
			prepared, err := callbacks.Prepare(round)
			if attempt == 0 && errors.Is(err, ErrRefreshProjection) {
				continue
			}
			request = prepared
			if err != nil {
				return err
			}
			request.History = append([]llm.Message(nil), request.History...)
			for i, message := range request.History {
				if len(message.ToolCalls) > 0 {
					request.History[i].ReasoningContent = reasoningByCall[message.ToolCalls[0].ID]
				}
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if request.Validate != nil {
				if err := request.Validate(ctx, request.History, request.Tools); err != nil {
					if attempt == 0 && errors.Is(err, ErrRefreshProjection) {
						continue
					}
					return err
				}
			}
			break
		}
		if callbacks.BeforeComplete != nil {
			callbacks.BeforeComplete(round, request)
		}
		var response Response
		trace := func(event llm.TraceEvent) {
			if event.Phase == llm.TracePhaseResponse || event.Phase == llm.TracePhaseError {
				response.Trace = event
			}
		}
		if request.Stream != nil {
			response.Message, response.Err = client.CompleteStreaming(ctx, request.History, request.Tools, request.Stream, trace)
		} else {
			response.Message, response.Err = client.CompleteTraced(ctx, request.History, request.Tools, trace)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		reply := response.Message
		if response.Err == nil && cfg.ThinkingProtocol == llm.ThinkingDeepSeek && cfg.Effort != "none" && !cfg.DisableThinking && reply.ReasoningContent != "" && len(reply.ToolCalls) > 0 && reply.ToolCalls[0].ID != "" {
			reasoningByCall[reply.ToolCalls[0].ID] = reply.ReasoningContent
		}
		more, handleErr := callbacks.Handle(round, response)
		if handleErr != nil {
			return handleErr
		}
		if response.Err != nil {
			return response.Err
		}
		if !more || len(reply.ToolCalls) == 0 {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	return fmt.Errorf("%w（%d 轮），已终止本轮对话", ErrToolRoundLimit, maxRounds)
}
