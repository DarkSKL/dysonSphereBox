package llm

// 文件职责：实现 OpenAI 兼容 /chat/completions 非流式客户端，负责请求构造、响应解析与错误分类。
// 使用：service/agent 的会话循环在每轮模型推理时调用 Complete。
// 边界：不保存会话、不执行工具、不记录 API Key；只处理单次 HTTP 请求。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// maxResponseBytes 职责：限制模型响应体读取大小；使用：Complete 读取响应时；边界：超出按错误处理，防止内存膨胀。
const maxResponseBytes = 4 * 1024 * 1024

// Client 封装一次模型连接配置。
// 使用：由 AgentService 按当前配置构造并调用 Complete；边界：不缓存响应、不并发安全依赖内部状态。
type Client struct {
	// cfg 职责：保存连接配置；使用：构造请求；边界：构造后不变。
	cfg Config
	// httpClient 职责：执行 HTTP 请求；使用：Complete；边界：带整体超时。
	httpClient *http.Client
}

// NewClient 创建 OpenAI 兼容客户端。
// 使用：AgentService 在发送消息前按当前配置创建；边界：配置校验由调用方完成，这里只补默认超时。
func NewClient(cfg Config) *Client {
	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	return &Client{cfg: cfg, httpClient: &http.Client{Timeout: timeout}}
}

// chatRequest 描述请求体。
// 使用：Complete 序列化；边界：不包含流式参数。
type chatRequest struct {
	// Effort 指定兼容接口推理强度，默认不发送。
	Effort string `json:"reasoning_effort,omitempty"`
	// Thinking 仅在显式选择 DeepSeek 思考模式时发送。
	Thinking map[string]string `json:"thinking,omitempty"`
	// Model 职责：模型名；使用：服务端路由；边界：非空。
	Model string `json:"model"`
	// Messages 职责：对话历史；使用：模型上下文；边界：按顺序传递。
	Messages []Message `json:"messages"`
	// Tools 职责：可用工具；使用：function calling；边界：为空时省略。
	Tools []ToolDefEnvelope `json:"tools,omitempty"`
	// ToolChoice 职责：工具选择策略；使用：有工具时固定 auto；边界：无工具时省略。
	ToolChoice string `json:"tool_choice,omitempty"`
	// Stream 职责：是否流式；使用：一期固定 false；边界：服务端不得返回 SSE。
	Stream bool `json:"stream"`
}

// chatResponse 描述非流式响应体。
// 使用：Complete 解析；边界：只读取首个 choice。
type chatResponse struct {
	// Choices 职责：候选回复；使用：取首条；边界：空数组视为响应非法。
	Choices []struct {
		// Message 职责：助手消息；使用：转换为 Message 返回；边界：可能含 tool_calls。
		Message Message `json:"message"`
		// FinishReason 职责：结束原因；使用：诊断；边界：不参与业务分支。
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	// Error 职责：服务端错误；使用：非 2xx 或业务错误提示；边界：可能为 nil。
	Error *struct {
		// Message 职责：错误说明；使用：返回给用户；边界：不透传请求头。
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// Complete 调用模型并返回助手消息。
// 使用：会话循环每轮调用；边界：超时/网络/非 2xx/响应非法返回中文错误，不泄露密钥与请求头。
func (c *Client) Complete(ctx context.Context, messages []Message, tools []ToolDef) (Message, error) {
	return c.CompleteTraced(ctx, messages, tools, nil)
}

// CompleteTraced 调用模型并在响应/错误阶段通过 observer 报告诊断摘要。
// 使用：会话循环写入系统日志摘要；边界：observer 不接收 Authorization 头、请求体或响应体，调用失败仍保持原错误返回语义。
func (c *Client) CompleteTraced(ctx context.Context, messages []Message, tools []ToolDef, observer TraceObserver) (Message, error) {
	if strings.TrimSpace(c.cfg.BaseURL) == "" || strings.TrimSpace(c.cfg.Model) == "" {
		return Message{}, errors.New("模型连接未配置")
	}
	body := chatRequest{Model: c.cfg.Model, Messages: messages, Stream: false, Effort: c.cfg.Effort}
	if c.cfg.AccountRequest != nil {
		body.Model = "auto"
	}
	if c.cfg.DeepSeek && c.cfg.Effort != "" {
		if c.cfg.Effort == "none" {
			body.Effort = ""
			body.Thinking = map[string]string{"type": "disabled"}
		} else {
			body.Thinking = map[string]string{"type": "enabled"}
		}
	}
	if len(tools) > 0 {
		body.Tools = make([]ToolDefEnvelope, 0, len(tools))
		for _, tool := range tools {
			body.Tools = append(body.Tools, ToolDefEnvelope{Type: "function", Function: tool})
		}
		body.ToolChoice = "auto"
	}
	payload, err := json.Marshal(body)
	if err != nil {
		msg := fmt.Sprintf("序列化模型请求失败：%v", err)
		if observer != nil {
			observer(TraceEvent{Phase: TracePhaseError, Model: c.cfg.Model, Error: msg})
		}
		return Message{}, fmt.Errorf("序列化模型请求失败：%w", err)
	}
	endpoint := strings.TrimRight(strings.TrimSpace(c.cfg.BaseURL), "/") + "/chat/completions"
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		msg := fmt.Sprintf("构造模型请求失败：%v", err)
		if observer != nil {
			observer(TraceEvent{Phase: TracePhaseError, Model: c.cfg.Model, Endpoint: endpoint, Error: msg})
		}
		return Message{}, fmt.Errorf("构造模型请求失败：%w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(c.cfg.APIKey) != "" {
		request.Header.Set("Authorization", "Bearer "+strings.TrimSpace(c.cfg.APIKey))
	}
	startedAt := time.Now()
	send := c.httpClient.Do
	if c.cfg.AccountRequest != nil {
		send = c.cfg.AccountRequest
	}
	response, err := send(request)
	if err != nil {
		msg := fmt.Sprintf("模型请求失败：%v", err)
		if ctx.Err() != nil {
			msg = "模型请求已取消"
		}
		if observer != nil {
			observer(TraceEvent{
				Phase:      TracePhaseError,
				Model:      c.cfg.Model,
				Endpoint:   endpoint,
				DurationMs: time.Since(startedAt).Milliseconds(),
				Error:      msg,
			})
		}
		if ctx.Err() != nil {
			return Message{}, errors.New("模型请求已取消")
		}
		return Message{}, fmt.Errorf("模型请求失败：%w", err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		msg := fmt.Sprintf("读取模型响应失败：%v", err)
		if observer != nil {
			observer(TraceEvent{
				Phase:      TracePhaseResponse,
				Model:      c.cfg.Model,
				Endpoint:   endpoint,
				HTTPStatus: response.StatusCode,
				DurationMs: time.Since(startedAt).Milliseconds(),
				Error:      msg,
			})
		}
		return Message{}, fmt.Errorf("读取模型响应失败：%w", err)
	}
	if observer != nil {
		observer(TraceEvent{
			Phase:      TracePhaseResponse,
			Model:      c.cfg.Model,
			Endpoint:   endpoint,
			HTTPStatus: response.StatusCode,
			DurationMs: time.Since(startedAt).Milliseconds(),
		})
	}
	if len(raw) > maxResponseBytes {
		return Message{}, errors.New("模型响应超过大小上限")
	}
	var parsed chatResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			return Message{}, fmt.Errorf("模型服务返回 HTTP %d", response.StatusCode)
		}
		return Message{}, errors.New("模型响应不是合法 JSON")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		message := fmt.Sprintf("模型服务返回 HTTP %d", response.StatusCode)
		if parsed.Error != nil && strings.TrimSpace(parsed.Error.Message) != "" {
			message += "：" + strings.TrimSpace(parsed.Error.Message)
		}
		return Message{}, errors.New(message)
	}
	if len(parsed.Choices) == 0 {
		return Message{}, errors.New("模型响应缺少回复内容")
	}
	reply := parsed.Choices[0].Message
	reply.Role = "assistant"
	for index := range reply.ToolCalls {
		if strings.TrimSpace(reply.ToolCalls[index].Type) == "" {
			reply.ToolCalls[index].Type = "function"
		}
		if strings.TrimSpace(reply.ToolCalls[index].ID) == "" {
			reply.ToolCalls[index].ID = fmt.Sprintf("call_%d", index)
		}
	}
	return reply, nil
}
