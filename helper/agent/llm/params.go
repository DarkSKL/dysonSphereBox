package llm

// 文件职责：集中维护不同模型的请求参数格式注册表，将统一公开档位适配为各模型协议字段。
// 使用：聊天与 Messages 请求构造前调用 AdaptReasoningParameters；边界：不读取密钥、不发送网络请求，默认使用 OpenAI reasoning_effort 格式。

import "strings"

// 请求参数适配档位常量组：标识注册表中已登记的格式。
const (
	// ReasoningProfileOpenAI 职责：默认 OpenAI reasoning_effort 格式；使用：未命中专用模型适配时；边界：不发送 thinking 开关。
	ReasoningProfileOpenAI = "openai"
	// ReasoningProfileNone 职责：不发送思考参数；使用：不支持思考的模型；边界：忽略公开档位。
	ReasoningProfileNone = "none"
	// ReasoningProfileDeepSeek 职责：DeepSeek Chat 兼容协议格式；使用：DeepSeek 模型；边界：关闭时只发送 disabled 开关。
	ReasoningProfileDeepSeek = "deepseek"
	// ReasoningProfileDeepSeekMessages 职责：DeepSeek Messages 格式；使用：DeepSeek Harness 账号通道；边界：档位写入 output_config。
	ReasoningProfileDeepSeekMessages = "deepseek-messages"
)

// AdaptedParameters 描述一次请求适配后的思考参数；使用：各协议请求体序列化；边界：只包含已确认需要发送的字段。
type AdaptedParameters struct {
	// Effort 职责：OpenAI 兼容 reasoning_effort 字段；使用：支持档位的聊天接口；边界：空值省略。
	Effort string
	// ThinkingType 职责：DeepSeek thinking.type 开关；使用：聊天与 Messages 协议；边界：空值省略。
	ThinkingType string
	// AnthropicEffort 职责：Messages output_config.effort 字段；使用：DeepSeek Messages 协议；边界：空值省略。
	AnthropicEffort string
}

// ReasoningAdapter 描述一种模型请求参数格式适配器；使用：注册表按档位或模型匹配；边界：无副作用且不修改配置。
type ReasoningAdapter struct {
	// Adapt 职责：将公开档位转换为协议字段；使用：请求构造；边界：输入相同输出稳定。
	Adapt func(Config) AdaptedParameters
}

// modelReasoningBinding 描述模型前缀到参数格式的注册项；使用：未显式指定格式时按模型名称匹配；边界：仅做前缀匹配。
type modelReasoningBinding struct {
	// Prefix 职责：模型名称前缀；使用：模型识别；边界：空值不参与匹配。
	Prefix string
	// Profile 职责：命中的参数格式；使用：注册表查询；边界：必须在表中存在。
	Profile string
}

// reasoningAdapters 是模型参数格式注册表；使用：AdaptReasoningParameters 按格式或模型查询；边界：只读，新增格式在此登记。
var reasoningAdapters = map[string]ReasoningAdapter{
	ReasoningProfileOpenAI:           {Adapt: adaptOpenAIReasoning},
	ReasoningProfileNone:             {Adapt: func(Config) AdaptedParameters { return AdaptedParameters{} }},
	ReasoningProfileDeepSeek:         {Adapt: adaptDeepSeekReasoning},
	ReasoningProfileDeepSeekMessages: {Adapt: adaptDeepSeekMessagesReasoning},
}

// modelReasoningBindings 按模型名称注册专用格式；使用：未显式指定格式时匹配；边界：显式配置优先于模型注册。
var modelReasoningBindings = []modelReasoningBinding{
	{Prefix: "deepseek-", Profile: ReasoningProfileDeepSeek},
}

// AdaptReasoningParameters 职责：解析模型参数格式并转换公开档位；使用：所有模型请求序列化前；边界：未知格式回退 OpenAI 默认格式。
func AdaptReasoningParameters(cfg Config) AdaptedParameters {
	profile := strings.TrimSpace(cfg.ReasoningProfile)
	if profile == "" {
		profile = legacyReasoningProfile(cfg)
	}
	if profile == "" {
		profile = modelReasoningProfile(cfg.Model)
	}
	adapter, ok := reasoningAdapters[profile]
	if !ok {
		adapter = reasoningAdapters[ReasoningProfileOpenAI]
	}
	return adapter.Adapt(cfg)
}

// legacyReasoningProfile 职责：兼容旧思考协议字段；使用：未显式指定注册格式时；边界：无法识别时返回空以继续模型匹配。
func legacyReasoningProfile(cfg Config) string {
	switch cfg.ThinkingProtocol {
	case ThinkingNone:
		return ReasoningProfileNone
	case ThinkingDeepSeek:
		return ReasoningProfileDeepSeek
	case ThinkingReasoningEffort:
		return ReasoningProfileOpenAI
	}
	if cfg.Protocol == ProtocolAnthropic {
		return ReasoningProfileDeepSeekMessages
	}
	return ""
}

// modelReasoningProfile 职责：按模型名称匹配注册表；使用：未显式指定格式时；边界：未命中返回空并回退默认格式。
func modelReasoningProfile(model string) string {
	normalized := strings.ToLower(strings.TrimSpace(model))
	for _, binding := range modelReasoningBindings {
		if binding.Prefix != "" && strings.HasPrefix(normalized, binding.Prefix) {
			return binding.Profile
		}
	}
	return ""
}

// adaptOpenAIReasoning 职责：实现 OpenAI 默认格式；使用：通用兼容接口；边界：只输出 reasoning_effort。
func adaptOpenAIReasoning(cfg Config) AdaptedParameters {
	effort := strings.TrimSpace(cfg.Effort)
	if effort == "" {
		return AdaptedParameters{}
	}
	return AdaptedParameters{Effort: effort}
}

// adaptDeepSeekReasoning 职责：实现 DeepSeek Chat 格式；使用：聊天兼容请求；边界：关闭时省略 reasoning_effort。
func adaptDeepSeekReasoning(cfg Config) AdaptedParameters {
	effort := strings.TrimSpace(cfg.Effort)
	if effort == "" {
		return AdaptedParameters{}
	}
	if cfg.DisableThinking || effort == "none" || effort == "off" {
		return AdaptedParameters{ThinkingType: "disabled"}
	}
	return AdaptedParameters{Effort: effort, ThinkingType: "enabled"}
}

// adaptDeepSeekMessagesReasoning 职责：实现 DeepSeek Messages 格式；使用：Anthropic 兼容请求；边界：关闭时只发送 disabled 开关。
func adaptDeepSeekMessagesReasoning(cfg Config) AdaptedParameters {
	effort := strings.TrimSpace(cfg.Effort)
	if effort == "" && !cfg.DisableThinking {
		return AdaptedParameters{}
	}
	if cfg.DisableThinking || effort == "none" || effort == "off" {
		return AdaptedParameters{ThinkingType: "disabled"}
	}
	return AdaptedParameters{ThinkingType: "enabled", AnthropicEffort: effort}
}
