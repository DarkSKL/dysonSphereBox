package llm

// 文件职责：构建并执行 OpenAI 兼容聊天请求，分派 SSE 和 JSON 响应。
// 使用：会话循环调用 CompleteStreaming，单次非流式调用仍可使用 Complete。
// 边界：不重试推理、不记录请求正文和密钥，响应体大小和耗时均有限。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
)

// maxResponseBytes 职责：约束单次响应体；使用：JSON 与 SSE 解码；边界：超过 4 MiB 终止读取。
const maxResponseBytes = 4 << 20

// Client 职责：执行兼容聊天协议；使用：按当前连接配置创建；边界：不保存上下文和响应。
type Client struct {
	cfg        Config
	httpClient *http.Client
	timeout    time.Duration
}

// NewClient 职责：创建模型客户端；使用：每次会话运行；边界：默认请求时限为 120 秒。
func NewClient(cfg Config) *Client {
	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	return &Client{cfg: cfg, httpClient: &http.Client{}, timeout: timeout}
}

// chatRequest 职责：描述兼容请求正文；使用：单轮请求序列化；边界：不用请求正文传输凭据。
type chatRequest struct {
	MaxTokens int `json:"max_tokens,omitempty"` // 独立学习请求输出限额，默认省略。
	// Effort 职责：指定推理强度；使用：支持档位的协议；边界：空值省略。
	Effort string `json:"reasoning_effort,omitempty"`
	// Thinking 职责：指定思考开关；使用：DeepSeek 协议；边界：未选择时省略。
	Thinking map[string]string `json:"thinking,omitempty"`
	// Model 职责：模型编码；使用：兼容接口路由；边界：必填。
	Model string `json:"model"`
	// Messages 职责：保留对话顺序；使用：推理上下文；边界：保持原始内容。
	Messages []Message `json:"messages"`
	// Tools 职责：定义可调用工具；使用：工具选择；边界：为空时省略。
	Tools []ToolDefEnvelope `json:"tools,omitempty"`
	// ToolChoice 职责：指定工具选择策略；使用：提供工具时固定 auto；边界：无工具时省略。
	ToolChoice string `json:"tool_choice,omitempty"`
	// Stream 职责：请求流式回复；使用：会话逐步刷新；边界：同时接受完整 JSON 回执。
	Stream bool `json:"stream"`
}

// chatResponse 职责：描述兼容响应；使用：完整响应和流式事件共用；边界：网关错误详情仅用于本地分类。
type chatResponse struct {
	Usage json.RawMessage `json:"usage"` // 可选统计独立解码，缺损不影响回复。
	// Choices 职责：承载模型候选；使用：提取首个选项；边界：流末 usage 事件可无选项。
	Choices []chatChoice `json:"choices"`
	// Error 职责：定位网关错误分类；使用：生成固定提示；边界：保留原始值以兼容不同供应商的错误格式。
	Error json.RawMessage `json:"error"`
}

// chatChoice 职责：定义一个回复候选；使用：同一 JSON 解码器处理独立消息与增量；边界：仅选择首个候选。
type chatChoice struct {
	// Index 职责：定位候选；使用：流式关联；边界：旧实现省略时默认首项。
	Index int `json:"index"`
	// Message 职责：承载完整回复；使用：非流式响应；边界：流式帧可省略。
	Message Message `json:"message"`
	// Delta 职责：承载增量；使用：SSE；边界：可能仅包含角色或工具参数片段。
	Delta streamDelta `json:"delta"`
	// FinishReason 职责：判断已结束候选；使用：兼容 EOF 收束的流；边界：未结束为空。
	FinishReason string `json:"finish_reason"`
}

// Complete 职责：发起非流式请求；使用：只需要最终消息的调用方；边界：无诊断回调。
func (c *Client) Complete(ctx context.Context, messages []Message, tools []ToolDef) (Message, error) {
	return c.CompleteTraced(ctx, messages, tools, nil)
}

// CompleteTraced 职责：发起非流式请求并报告诊断；使用：单次完整响应调用；边界：只回调一次脱敏诊断。
func (c *Client) CompleteTraced(ctx context.Context, messages []Message, tools []ToolDef, observer TraceObserver) (Message, error) {
	return c.complete(ctx, messages, tools, false, nil, observer)
}

// CompleteStreaming 职责：发起流式请求并持续报告可见文本快照；使用：交互会话；边界：错误时返回已收到的部分回复，工具仅在成功后执行。
func (c *Client) CompleteStreaming(ctx context.Context, messages []Message, tools []ToolDef, update StreamObserver, trace TraceObserver) (Message, error) {
	return c.complete(ctx, messages, tools, true, update, trace)
}

// complete 职责：执行共享请求与响应分派；使用：两种调用入口；边界：绝不因响应格式差异重发请求。
func (c *Client) complete(ctx context.Context, messages []Message, tools []ToolDef, stream bool, update StreamObserver, observer TraceObserver) (reply Message, err error) {
	if strings.TrimSpace(c.cfg.BaseURL) == "" || strings.TrimSpace(c.cfg.Model) == "" {
		return Message{}, errors.New("模型连接未配置")
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	trace := TraceEvent{Phase: TracePhaseError, Model: c.cfg.Model}
	started := time.Now()
	if observer != nil {
		defer func() {
			trace.DurationMs = time.Since(started).Milliseconds()
			if err != nil {
				trace.Error = err.Error()
			}
			observer(trace)
		}()
	}
	var payload []byte
	endpoint := strings.TrimRight(strings.TrimSpace(c.cfg.BaseURL), "/") + "/chat/completions"
	if c.cfg.Protocol == ProtocolAnthropic {
		payload, err = json.Marshal(anthropicRequestBody(c.cfg, messages, tools, stream))
		endpoint = anthropicEndpoint(c.cfg.BaseURL)
	} else {
		payload, err = json.Marshal(c.requestBody(messages, tools, stream))
	}
	if err != nil {
		return Message{}, errors.New("序列化模型请求失败")
	}
	trace.RequestBytes = len(payload)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return Message{}, errors.New("模型请求地址无效")
	}
	// 诊断只保留脱敏后的路径地址，URL 用户信息与查询参数不会进入日志。
	trace.Endpoint = request.URL.Scheme + "://" + request.URL.Host + request.URL.EscapedPath()
	request.Header.Set("Content-Type", "application/json")
	if stream {
		request.Header.Set("Accept", "text/event-stream, application/json")
	}
	if c.cfg.Protocol == ProtocolAnthropic {
		request.Header.Set("anthropic-version", "2023-06-01")
		if key := strings.TrimSpace(c.cfg.APIKey); key != "" {
			request.Header.Set("x-api-key", key)
		}
	} else if key := strings.TrimSpace(c.cfg.APIKey); key != "" {
		request.Header.Set("Authorization", "Bearer "+key)
	}
	send := c.httpClient.Do
	if c.cfg.Request != nil {
		send = c.cfg.Request
	}
	response, err := send(request)
	if err != nil {
		return Message{}, ioFailure(ctx, err, "无法连接模型服务，请稍后重试")
	}
	defer response.Body.Close()
	trace.Phase, trace.HTTPStatus = TracePhaseResponse, response.StatusCode
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		if c.cfg.Protocol == ProtocolAnthropic {
			return Message{}, anthropicResponseFailure(response)
		}
		return Message{}, responseFailure(response)
	}
	contentType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if contentType == "text/event-stream" {
		if c.cfg.Protocol == ProtocolAnthropic {
			return readAnthropicStream(ctx, response.Body, update)
		}
		return readStream(ctx, response.Body, update, &trace.Usage)
	}
	if c.cfg.Protocol == ProtocolAnthropic {
		return readAnthropicJSONReply(ctx, response.Body)
	}
	return readJSONReply(ctx, response.Body, &trace.Usage)
}

// requestBody 职责：构造推理参数及工具；使用：模型请求编码；边界：思考参数统一由模型参数注册表适配。
func (c *Client) requestBody(messages []Message, tools []ToolDef, stream bool) chatRequest {
	body := chatRequest{Model: c.cfg.Model, Messages: messages, Stream: stream}
	if c.cfg.MaxTokens > 0 {
		body.MaxTokens = c.cfg.MaxTokens
	}
	params := AdaptReasoningParameters(c.cfg)
	body.Effort = params.Effort
	if params.ThinkingType != "" {
		body.Thinking = map[string]string{"type": params.ThinkingType}
	}
	if len(tools) > 0 {
		body.Tools = toolEnvelopes(tools)
		body.ToolChoice = "auto"
	}
	return body
}

// readJSONReply 职责：解码完整兼容回复；使用：常规 JSON 与 SSE 请求的 JSON 回退；边界：响应超过上限或缺少候选返回错误。
func readJSONReply(ctx context.Context, body io.Reader, usage *Usage) (Message, error) {
	raw, err := io.ReadAll(io.LimitReader(body, maxResponseBytes+1))
	if err != nil {
		return Message{}, ioFailure(ctx, err, "读取模型响应失败，请稍后重试")
	}
	if len(raw) > maxResponseBytes {
		return Message{}, errors.New("模型响应超过大小上限")
	}
	var parsed chatResponse
	if json.Unmarshal(raw, &parsed) != nil {
		return Message{}, errors.New("模型响应不是合法 JSON")
	}
	usage.merge(parsed.Usage)
	if hasProtocolError(parsed.Error) {
		return Message{}, protocolFailure(0, parsed.Error, "")
	}
	if len(parsed.Choices) == 0 {
		return Message{}, errors.New("模型响应缺少回复内容")
	}
	return assistantReply(parsed.Choices[0].Message), nil
}

// assistantReply 职责：补齐通用助手字段；使用：JSON 与 SSE 解码结果；边界：不修改工具参数。
func assistantReply(reply Message) Message {
	reply.Role = "assistant"
	for index := range reply.ToolCalls {
		if strings.TrimSpace(reply.ToolCalls[index].Type) == "" {
			reply.ToolCalls[index].Type = "function"
		}
		if strings.TrimSpace(reply.ToolCalls[index].ID) == "" {
			reply.ToolCalls[index].ID = fmt.Sprintf("call_%d", index)
		}
	}
	return reply
}
