package llm

// 文件职责：定义 OpenAI 兼容聊天接口所需的消息、工具定义、配置与错误类型。
// 使用：service/agent 组装请求与解析响应，agent/llm 客户端消费这些类型。
// 边界：只描述传输层契约，不包含会话状态或业务 DTO。

import (
	"encoding/json"
	"net/http"
	"strings"
)

// 职责：定义公开思考协议；使用：连接配置与请求构造；边界：空协议沿用普通 OpenAI 兼容档位。
const (
	// ThinkingNone 职责：关闭思考参数；使用：不支持思考的模型；边界：省略全部思考字段。
	ThinkingNone = "none"
	// ThinkingDeepSeek 职责：选择 DeepSeek 开关和档位；使用：兼容请求；边界：关闭时不发档位。
	ThinkingDeepSeek = "deepseek"
	// ThinkingReasoningEffort 职责：选择通用档位参数；使用：OpenAI 兼容请求；边界：不发 DeepSeek 开关。
	ThinkingReasoningEffort = "reasoning_effort"
	// ProtocolAnthropic 职责：选择 DeepSeek Messages 兼容协议；使用：DeepSeek Harness 账号通道；边界：空值仍为 OpenAI 兼容协议。
	ProtocolAnthropic = "anthropic"
)

// StreamObserver 职责：接收累计可见回复；使用：交互会话节流更新；边界：同步执行且不包含未完成的工具调用。
type StreamObserver func(Message)

// Config 描述一次 OpenAI 兼容接口连接配置。
// 使用：由 AgentService 从 Agent 分组配置构造客户端；边界：APIKey 只进入请求头，不序列化给前端。
type Config struct {
	// MaxTokens 职责：限制单次输出令牌数；使用：兼容请求与独立学习请求；边界：非正数时省略或使用协议默认上限。
	MaxTokens int
	// Request 职责：覆盖 HTTP 发送与认证策略；使用：受管连接；边界：默认使用标准客户端。
	Request func(*http.Request) (*http.Response, error)
	// Protocol 职责：选择请求协议；使用：Messages 账号通道；边界：空值沿用 OpenAI 兼容协议。
	Protocol string
	// Effort 控制本次推理强度，空值时请求省略该字段。
	Effort string
	// ThinkingProtocol 职责：兼容旧思考协议标识；使用：会话推理续轮判断与旧配置；边界：请求参数格式以 ReasoningProfile 注册表为准。
	ThinkingProtocol string
	// ReasoningProfile 职责：指定模型参数格式注册项；使用：请求构造；边界：空值按模型名称匹配后回退 OpenAI 默认格式。
	ReasoningProfile string
	// DisableThinking 职责：标识映射为关闭的公开档位；使用：DeepSeek 参数转换；边界：不影响普通档位协议。
	DisableThinking bool
	// BaseURL 职责：接口前缀地址；使用：拼接 /chat/completions；边界：必须为 http/https 地址。
	BaseURL string
	// Model 职责：模型名称；使用：请求体 model 字段；边界：不能为空。
	Model string
	// APIKey 职责：访问密钥；使用：Authorization Bearer；边界：为空时不发送鉴权头。
	APIKey string
	// TimeoutSeconds 职责：单次请求超时秒数；使用：http.Client；边界：小于等于 0 时使用 120 秒。
	TimeoutSeconds int
}

// ToolCall 描述模型返回的一次工具调用。
// 使用：会话循环逐个转发给 内存注册表；边界：Arguments 保留原始 JSON 字符串。
type ToolCall struct {
	// ID 职责：工具调用标识；使用：回传 tool 消息关联；边界：模型生成，不保证格式。
	ID string `json:"id"`
	// Type 职责：调用类型；使用：OpenAI 协议兼容；边界：固定 function。
	Type string `json:"type"`
	// Function 职责：函数名与参数；使用：解析工具名和参数；边界：参数可能不是合法 JSON。
	Function ToolCallFunction `json:"function"`
}

// ToolCallFunction 描述工具调用函数部分。
// 使用：ToolCall 内嵌；边界：不包含执行结果。
type ToolCallFunction struct {
	// Name 职责：工具名称；使用：调用管道；边界：未知名称按工具错误处理。
	Name string `json:"name"`
	// Arguments 职责：JSON 参数字符串；使用：传给内核；边界：空字符串按空对象处理。
	Arguments string `json:"arguments"`
}

// Message 描述发送或接收的聊天消息。
// 使用：客户端序列化历史消息与解析响应；边界：tool 消息必须带 ToolCallID。
type Message struct {
	// Role 职责：消息角色；使用：system/user/assistant/tool；边界：不支持其他角色。
	Role string `json:"role"`
	// Content 职责：文本内容；使用：模型输入与最终回复；边界：工具调用消息可为空。
	Content string `json:"content,omitempty"`
	// ToolCalls 职责：助手发起的工具调用；使用：assistant 消息；边界：仅存在工具调用时填写。
	ToolCalls []ToolCall `json:"tool_calls,omitempty"`
	// ToolCallID 职责：关联的工具调用标识；使用：tool 消息；边界：必须对应前一条 assistant 调用。
	ToolCallID string `json:"tool_call_id,omitempty"`
	// Name 职责：工具名称；使用：tool 消息可选标记；边界：不参与鉴权。
	Name string `json:"name,omitempty"`
	// ReasoningContent 职责：保存模型返回的思考内容字段 reasoning_content；使用：解析响应后写入思考日志；边界：仅在 DeepSeek 同次工具续轮回传，可能为空。
	ReasoningContent string `json:"reasoning_content,omitempty"`
	// ReasoningSignature 职责：保存 Messages 思考块签名；使用：同一协议后续轮次回传；边界：不进入 OpenAI 兼容请求体。
	ReasoningSignature string `json:"-"`
	// Reasoning 职责：保存部分兼容接口返回的思考内容字段 reasoning；使用：ReasoningText 作为兜底读取；边界：不写回后续模型请求，可能为空。
	Reasoning string `json:"reasoning,omitempty"`
}

// ReasoningText 返回模型回复中的思考文本。
// 职责：兼容 reasoning_content 与 reasoning 字段；使用：会话循环记录 AI 思考日志；边界：优先 reasoning_content，都为空返回空字符串，不推断思考内容。
func (m Message) ReasoningText() string {
	if text := strings.TrimSpace(m.ReasoningContent); text != "" {
		return text
	}
	return strings.TrimSpace(m.Reasoning)
}

// ToolDef 描述暴露给模型的函数工具。
// 使用：由 内存注册表 工具清单转换；边界：Parameters 必须是合法 JSON Schema 对象。
type ToolDef struct {
	// Group 职责：记录业务分组；使用：本地筛选；边界：不发送给模型。
	Group string `json:"-"`
	// Name 职责：函数名；使用：模型 tool_calls 路由；边界：snake_case 唯一。
	Name string `json:"name"`
	// Description 职责：函数说明；使用：模型选择工具；边界：不包含敏感配置。
	Description string `json:"description"`
	// Parameters 职责：参数 JSON Schema；使用：模型生成参数；边界：服务端仍独立校验。
	Parameters json.RawMessage `json:"parameters"`
}

// TracePhase 描述一次模型 API 调用事件的阶段。
// 使用：CompleteTraced 观察者回调；边界：不包含请求头或密钥。
type TracePhase string

const (
	// TracePhaseResponse 表示已收到 HTTP 响应（含非 2xx）。
	TracePhaseResponse TracePhase = "response"
	// TracePhaseError 表示传输层或读取响应失败。
	TracePhaseError TracePhase = "error"
)

// TraceEvent 描述一次模型 API 调用的诊断摘要。
// 使用：service/agent 写入系统日志时读取状态、耗时与错误；边界：只包含元信息，不包含请求体、响应体、Authorization 头或 API Key。
type TraceEvent struct {
	Usage        Usage // 同一次应答的实际用量，缺失项保留空。
	RequestBytes int   // 请求序列化字节数。
	// Phase 职责：事件阶段；使用：区分响应与错误。
	Phase TracePhase
	// Model 职责：请求体 model 字段。
	Model string
	// Endpoint 职责：实际请求的 /chat/completions 地址。
	Endpoint string
	// HTTPStatus 职责：HTTP 状态码；使用：响应阶段日志。
	HTTPStatus int
	// DurationMs 职责：HTTP 调用耗时（毫秒）。
	DurationMs int64
	// Error 职责：调用失败原因；使用：错误阶段日志。
	Error string
}

// TraceObserver 接收模型 API 调用诊断事件。
// 使用：CompleteTraced 可选参数；边界：同步回调，不应阻塞网络请求。
type TraceObserver func(TraceEvent)

// ToolDefEnvelope 是 OpenAI tools 数组元素。
// 使用：请求体序列化；边界：只支持 function 类型。
type ToolDefEnvelope struct {
	// Type 职责：工具类型；使用：OpenAI 协议；边界：固定 function。
	Type string `json:"type"`
	// Function 职责：工具定义；使用：模型理解工具；边界：与 ToolDef 字段一致。
	Function ToolDef `json:"function"`
}
