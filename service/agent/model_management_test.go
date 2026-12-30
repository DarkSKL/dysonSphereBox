package agent

// 文件职责：使用临时配置库验证账号默认值、只读边界和模型档位管理。
// 使用：运行服务层测试；边界：不访问远端服务或真实账号。

import (
	agentConstant "DysonSphereBox/constant/agent"
	agentSettings "DysonSphereBox/helper/agent/settings"
	"testing"
)

// TestAccountModelManagement 验证默认账号与第三方配置互不污染，覆盖档位映射及删除当前连接后的回退。
func TestAccountModelManagement(t *testing.T) {
	setupAgentSessionDB(t)
	s := &AgentService{}
	settings, err := s.GetSettings()
	if err != nil || settings.Provider != agentConstant.AccountProvider || settings.Model != agentConstant.AccountModel || settings.HasAPIKey || len(settings.Profiles) != 0 {
		t.Fatalf("默认配置异常：%+v %v", settings, err)
	}
	if _, err = s.SelectModel(agentConstant.AccountProvider, "", "", "high"); err == nil {
		t.Fatal("未登录不应允许选择账号模型")
	}
	if _, err = s.ManageProvider("delete", ProviderProfileDTO{Provider: agentConstant.AccountProvider}, ""); err == nil {
		t.Fatal("不允许删除账号")
	}
	p := ProviderProfileDTO{Provider: "gateway", Preset: "custom", BaseURL: "https://example.invalid/v1", Label: "测试连接", Models: []agentSettings.ModelOption{{ID: "model", Levels: map[string]string{"high": "custom-high"}}}}
	settings, err = s.ManageProvider("create", p, "secret")
	if err != nil || settings.Provider != agentConstant.AccountProvider || len(settings.Profiles) != 1 {
		t.Fatalf("创建意外切换模型：%+v %v", settings, err)
	}
	if _, err = s.SelectModel(p.Provider, p.BaseURL, "model", "low"); err == nil {
		t.Fatal("不应接受未配置的档位")
	}
	if _, err = s.SelectModel(p.Provider, p.BaseURL, "model", "high"); err != nil {
		t.Fatal(err)
	}
	if cfg := s.llmConfig(); cfg.Effort != "custom-high" || cfg.APIKey != "secret" {
		t.Fatal("未正确应用档位或凭据")
	}
	p.Models[0].Levels = nil
	if _, err = s.ManageProvider("update", p, ""); err != nil {
		t.Fatal(err)
	}
	if cfg := s.llmConfig(); cfg.Effort != "" || cfg.APIKey != "secret" {
		t.Fatal("关闭思考或保留密钥失败")
	}
	p.BaseURL = "https://other.invalid/v1"
	if _, err = s.ManageProvider("update", p, ""); err != nil {
		t.Fatal(err)
	}
	if s.llmConfig().APIKey != "" {
		t.Fatal("跨地址复用了密钥")
	}
	if _, err = s.ManageProvider("update", p, "new-secret"); err != nil {
		t.Fatal(err)
	}
	saved, err := s.ManageProvider("delete", p, "")
	if err != nil || saved.Provider != agentConstant.AccountProvider || saved.Model != agentConstant.AccountModel || saved.HasAPIKey || len(saved.Profiles) != 0 {
		t.Fatalf("删除唯一的当前提供商后未回退到账号模型：%+v %v", saved, err)
	}
	for _, key := range []string{agentConstant.ConfigKeyAPIKey, agentConstant.ConfigKeyBaseURL, agentConstant.ConfigKeyModel} {
		if s.readConfig(key) != "" {
			t.Fatalf("删除后仍保留旧连接字段 %s", key)
		}
	}
}

// TestDeleteLegacyActiveProvider 验证旧版未建档的当前连接可以删除；仅使用临时库，其他连接档案及权限保持原值。
func TestDeleteLegacyActiveProvider(t *testing.T) {
	setupAgentSessionDB(t)
	s := &AgentService{}
	setTestAgentConfig(t, agentConstant.ConfigKeyBaseURL, "https://legacy.invalid/v1")
	setTestAgentConfig(t, agentConstant.ConfigKeyModel, "legacy-model")
	setTestAgentConfig(t, agentConstant.ConfigKeyAPIKey, "legacy-key")
	setTestAgentConfig(t, agentConstant.ConfigKeyAllowModWrite, "true")
	other := ProviderProfileDTO{Provider: "other", BaseURL: "https://other.invalid/v1", Label: "其他连接", Models: []agentSettings.ModelOption{{ID: "other-model"}}}
	if _, err := s.ManageProvider("create", other, "other-key"); err != nil {
		t.Fatal(err)
	}
	saved, err := s.ManageProvider("delete", ProviderProfileDTO{Provider: agentConstant.DefaultProviderID}, "")
	if err != nil || saved.Provider != agentConstant.AccountProvider || !saved.AllowModWrite ||
		len(saved.Profiles) != 1 || saved.Profiles[0].Provider != other.Provider || !saved.Profiles[0].HasAPIKey {
		t.Fatalf("删除旧版当前连接后配置异常：%+v %v", saved, err)
	}
}

// TestPresetCredentialScope 验证环境认证仅作用于预设原始地址，使用临时变量，不访问网络。
func TestPresetCredentialScope(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "test-key")
	profile := agentSettings.Profile{Preset: "openai", BaseURL: "https://api.openai.com/v1"}
	if profile.EnvironmentKey() != "test-key" {
		t.Fatal("未读取官方地址对应的环境变量")
	}
	profile.BaseURL = "https://example.invalid/v1"
	if profile.EnvironmentKey() != "" {
		t.Fatal("自定义地址不应继承环境变量")
	}
}
