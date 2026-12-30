package llm

// 文件职责：验证 OpenAI 默认模型目录解析与模型格式注册表适配。使用：离线单元测试；边界：不访问网络或真实账号。

import (
	"slices"
	"testing"
)

// TestParseModelCatalogOpenAIDefault 职责：验证默认格式只依赖 OpenAI data[].id，并保持顺序去重。
func TestParseModelCatalogOpenAIDefault(t *testing.T) {
	raw := []byte(`{"object":"list","data":[
		{"id":"gpt-5","object":"model","created":1,"owned_by":"openai","name":"ignored"},
		{"id":"gpt-5","object":"model","owned_by":"openai"},
		{"id":"gpt-4o","object":"model","owned_by":"openai"},
		{"id":""}
	]}`)
	models, err := ParseModelCatalog(raw, ModelCatalogOptions{})
	if err != nil || len(models) != 2 || models[0].ID != "gpt-5" || models[1].ID != "gpt-4o" {
		t.Fatalf("OpenAI 默认解析异常：%+v %v", models, err)
	}
	if models[0].Name != "" || len(models[0].SupportedEfforts) != 0 {
		t.Fatalf("默认格式不应读取扩展字段：%+v", models[0])
	}
}

// TestParseModelCatalogDeepSeekRegisteredFormat 职责：验证 deepseek-* 注册格式提取能力字段并过滤无效档位。
func TestParseModelCatalogDeepSeekRegisteredFormat(t *testing.T) {
	raw := []byte(`{"data":[{"id":"deepseek-flash","name":"DeepSeek-V4.1-Flash","description":"fast",
		"context_window":1048576,"max_output_tokens":8192,
		"effort":{"supported_levels":["low","high","high","bad level","default","max"],"default_level":"high"}}]}`)
	models, err := ParseModelCatalog(raw, ModelCatalogOptions{Provider: "dsh-account"})
	if err != nil || len(models) != 1 {
		t.Fatalf("DeepSeek 解析异常：%+v %v", models, err)
	}
	model := models[0]
	if model.Name != "DeepSeek-V4.1-Flash" || model.ContextWindow != 1048576 || model.MaxOutputTokens != 8192 ||
		model.DefaultEffort != "high" || !slices.Equal(model.SupportedEfforts, []string{"low", "high", "max"}) {
		t.Fatalf("DeepSeek 能力字段异常：%+v", model)
	}
}

// TestParseModelCatalogRejectsInvalidPayload 职责：验证缺少 OpenAI data 数组时返回错误。
func TestParseModelCatalogRejectsInvalidPayload(t *testing.T) {
	if _, err := ParseModelCatalog([]byte(`{"models":["a"]}`), ModelCatalogOptions{}); err == nil {
		t.Fatal("缺少 data 字段应返回错误")
	}
	if _, err := ParseModelCatalog([]byte(`{bad`), ModelCatalogOptions{}); err == nil {
		t.Fatal("非法 JSON 应返回错误")
	}
}
