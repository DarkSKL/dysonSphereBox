package llm

// 文件职责：验证模型参数格式注册表的默认格式与模型定制适配。使用：离线单元测试；边界：不访问网络。

import "testing"

// TestReasoningAdapterRegistry 职责：覆盖 OpenAI 默认格式、DeepSeek 模型匹配与 Messages 定制格式。
func TestReasoningAdapterRegistry(t *testing.T) {
	cases := []struct {
		name string
		cfg  Config
		want AdaptedParameters
	}{
		{"openai-default", Config{Model: "gpt-5", Effort: "high"}, AdaptedParameters{Effort: "high"}},
		{"deepseek-model-pattern", Config{Model: "deepseek-chat", Effort: "max"}, AdaptedParameters{Effort: "max", ThinkingType: "enabled"}},
		{"deepseek-disabled", Config{Model: "deepseek-chat", Effort: "none"}, AdaptedParameters{ThinkingType: "disabled"}},
		{"deepseek-messages", Config{Model: "deepseek-flash", Effort: "high", ReasoningProfile: ReasoningProfileDeepSeekMessages}, AdaptedParameters{ThinkingType: "enabled", AnthropicEffort: "high"}},
		{"deepseek-messages-empty", Config{Model: "deepseek-flash", ReasoningProfile: ReasoningProfileDeepSeekMessages}, AdaptedParameters{}},
		{"none-profile", Config{Model: "gpt-5", Effort: "high", ReasoningProfile: ReasoningProfileNone}, AdaptedParameters{}},
	}
	for _, tc := range cases {
		if got := AdaptReasoningParameters(tc.cfg); got != tc.want {
			t.Fatalf("%s: got %+v want %+v", tc.name, got, tc.want)
		}
	}
}
