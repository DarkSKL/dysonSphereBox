package agent

// 文件职责：验证多厂商模型服务配置、密钥隔离、单独切换模型与模型列表密钥复用。
// 使用：执行 go test ./service/agent 时由测试框架调用。
// 边界：使用临时 SQLite 与本地 httptest 服务，不访问真实厂商接口或用户配置。

import (
	"DysonSphereBox/helper/agent/llm"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestProviderProfilesPreservePerProviderKeys 验证多厂商配置分别保存并可按厂商恢复。
// 使用：覆盖方案 B 的厂商切换与留空保留密钥；边界：更换 Base URL 时不得把旧密钥发送到新地址。
func TestProviderProfilesPreservePerProviderKeys(t *testing.T) {
	setupAgentSessionDB(t)
	service := &AgentService{}
	openai, err := service.SaveSettings(SaveSettingsRequest{
		Provider: "openai",
		BaseURL:  "https://api.openai.com/v1/",
		Model:    "gpt-4o-mini",
		APIKey:   "openai-key",
	})
	if err != nil {
		t.Fatalf("save openai settings: %v", err)
	}
	if openai.Provider != "openai" || openai.BaseURL != "https://api.openai.com/v1" || !openai.HasAPIKey {
		t.Fatalf("unexpected openai settings: %+v", openai)
	}
	deepseek, err := service.SaveSettings(SaveSettingsRequest{
		Provider: "deepseek",
		BaseURL:  "https://api.deepseek.com/v1",
		Model:    "deepseek-chat",
		APIKey:   "deepseek-key",
	})
	if err != nil {
		t.Fatalf("save deepseek settings: %v", err)
	}
	if deepseek.Provider != "deepseek" || len(deepseek.Profiles) != 2 {
		t.Fatalf("unexpected deepseek settings: %+v", deepseek)
	}
	if got := service.resolvedAPIKey("deepseek", "https://api.deepseek.com/v1", ""); got != "deepseek-key" {
		t.Fatalf("deepseek saved key = %q", got)
	}
	if got := service.resolvedAPIKey("deepseek", "https://other.example/v1", ""); got != "" {
		t.Fatalf("changed base URL reused key: %q", got)
	}
	reopened, err := service.SaveSettings(SaveSettingsRequest{
		Provider: "openai",
		BaseURL:  "https://api.openai.com/v1",
		Model:    "gpt-4o",
	})
	if err != nil {
		t.Fatalf("reopen openai settings: %v", err)
	}
	if reopened.Provider != "openai" || reopened.Model != "gpt-4o" || !reopened.HasAPIKey {
		t.Fatalf("unexpected reopened settings: %+v", reopened)
	}
	if got := service.resolvedAPIKey("openai", "https://api.openai.com/v1", ""); got != "openai-key" {
		t.Fatalf("openai saved key = %q", got)
	}
}

// TestSetModelUpdatesActiveProfileOnly 验证单独切换模型只修改当前厂商模型并保留密钥连接。
// 使用：主控输入框选择模型立即生效；边界：其他厂商配置和当前密钥保持不变。
func TestSetModelUpdatesActiveProfileOnly(t *testing.T) {
	setupAgentSessionDB(t)
	service := &AgentService{}
	if _, err := service.SaveSettings(SaveSettingsRequest{
		Provider: "openai", BaseURL: "https://api.openai.com/v1", Model: "gpt-4o-mini", APIKey: "key",
	}); err != nil {
		t.Fatalf("save settings: %v", err)
	}
	saved, err := service.SetModel("gpt-4o")
	if err != nil {
		t.Fatalf("SetModel returned error: %v", err)
	}
	if saved.Model != "gpt-4o" || saved.BaseURL != "https://api.openai.com/v1" || saved.Provider != "openai" || !saved.HasAPIKey {
		t.Fatalf("unexpected settings after model switch: %+v", saved)
	}
	if got := service.resolvedAPIKey("openai", "https://api.openai.com/v1", ""); got != "key" {
		t.Fatalf("API key changed after model switch: %q", got)
	}
}

// TestListModelsReusesSavedKey 验证模型列表请求在密钥留空时复用同厂商同地址的已保存密钥。
// 使用：设置页或主控菜单刷新模型列表；边界：只向匹配的本地测试服务发送 Bearer 头。
func TestListModelsReusesSavedKey(t *testing.T) {
	setupAgentSessionDB(t)
	var authorization string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		authorization = request.Header.Get("Authorization")
		_, _ = writer.Write([]byte(`{"data":[{"id":"test-model"}]}`))
	}))
	defer server.Close()
	service := &AgentService{}
	baseURL := server.URL + "/v1"
	if _, err := service.SaveSettings(SaveSettingsRequest{
		Provider: "custom", BaseURL: baseURL, Model: "test-model", APIKey: "saved-key",
	}); err != nil {
		t.Fatalf("save settings: %v", err)
	}
	result, err := service.ListModels(ListModelsRequest{Provider: "custom", BaseURL: baseURL})
	if err != nil {
		t.Fatalf("ListModels returned error: %v", err)
	}
	if authorization != "Bearer saved-key" {
		t.Fatalf("unexpected authorization header: %q", authorization)
	}
	if len(result.Models) != 1 || result.Models[0] != "test-model" {
		t.Fatalf("unexpected models: %#v", result.Models)
	}
}

// TestSelectModelEffort 验证主控跨厂商切换和思考设置。使用本机模拟接口检查请求，不访问外部模型。
func TestSelectModelEffort(t *testing.T) {
	setupAgentSessionDB(t)
	service := &AgentService{}
	payloads := make(chan map[string]any, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data map[string]any
		if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
			t.Error(err)
		}
		payloads <- data
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer server.Close()
	for _, provider := range []string{"openai", "deepseek"} {
		if _, err := service.SaveSettings(SaveSettingsRequest{Provider: provider, BaseURL: server.URL, Model: "a", APIKey: provider, AllowCommunity: true}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ provider, model, level, want, thinking string }{
		{"openai", "a", "high", "high", ""},
		{"deepseek", "a", "none", "", "disabled"},
		{"deepseek", "b", "max", "max", "enabled"},
		{"openai", "b", "", "", ""},
		{"openai", "a", "", "high", ""},
		{"openai", "a", "default", "", ""},
		{"deepseek", "a", "", "", "disabled"},
	} {
		saved, err := service.SelectModel(tc.provider, server.URL, tc.model, tc.level)
		if err != nil {
			t.Fatal(err)
		}
		cfg := service.llmConfig()
		if cfg.APIKey != tc.provider || !saved.AllowCommunity || cfg.Model != tc.model {
			t.Fatal("连接或权限错误")
		}
		if _, err := llm.NewClient(cfg).Complete(t.Context(), []llm.Message{{Role: "user", Content: "test"}}, nil); err != nil {
			t.Fatal(err)
		}
		body := <-payloads
		effort, _ := body["reasoning_effort"].(string)
		thinking, _ := body["thinking"].(map[string]any)
		mode, _ := thinking["type"].(string)
		if effort != tc.want || mode != tc.thinking || (tc.want == "" && body["reasoning_effort"] != nil) {
			t.Fatalf("%+v: %v", tc, body)
		}
	}
	if _, err := service.SelectModel("openai", server.URL+"/changed", "a", "low"); err == nil {
		t.Fatal("不应切换到过期地址")
	}
	if _, err := service.SelectModel("openai", server.URL, "a", "bad"); err == nil {
		t.Fatal("不应接受非法等级")
	}
}
