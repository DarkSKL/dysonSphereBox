package agent

// 文件职责：验证 DeepSeek Harness 模型选择校验与配置回显。使用：离线服务层测试；边界：不访问网络或真实账号。

import (
	"testing"

	agentConstant "DysonSphereBox/constant/agent"
)

// TestDSHModelSelection 职责：覆盖模型命中、档位保留与非法值拒绝。
func TestDSHModelSelection(t *testing.T) {
	setupAgentSessionDB(t)
	s := &AgentService{}
	setTestAgentConfig(t, agentConstant.ConfigKeyDSHModels, `[
		{"id":"deepseek-flash","name":"DeepSeek-V4.1-Flash","supportedEfforts":["low","high","max"],"defaultEffort":"low"},
		{"id":"deepseek-v4-pro","name":"DeepSeek-V4-Pro"}
	]`)
	setTestAgentConfig(t, agentConstant.ConfigKeyDSHSelection, `{"model":"deepseek-flash","effort":"high"}`)
	selection, err := s.resolveDSHSelection("deepseek-flash", "")
	if err != nil || selection.Model != "deepseek-flash" || selection.Effort != "high" {
		t.Fatalf("未保留同模型档位：%+v %v", selection, err)
	}
	selection, err = s.resolveDSHSelection("deepseek-v4-pro", "default")
	if err != nil || selection.Model != "deepseek-v4-pro" || selection.Effort != "" {
		t.Fatalf("显式默认档位异常：%+v %v", selection, err)
	}
	if _, err = s.resolveDSHSelection("deepseek-v4-pro", "medium"); err == nil {
		t.Fatal("不应接受未开放档位")
	}
	if _, err = s.resolveDSHSelection("deepseek-flash", "none"); err == nil {
		t.Fatal("不应凭空添加关闭档位")
	}
	setTestAgentConfig(t, agentConstant.ConfigKeyDSHSelection, `{"model":"deepseek-flash","effort":"medium"}`)
	if cfg := s.dshLLMConfig(); cfg.Effort != "low" {
		t.Fatalf("旧档位失效后应使用模型声明的默认值：%q", cfg.Effort)
	}
	setTestAgentConfig(t, agentConstant.ConfigKeyDSHSelection, `{"model":"deepseek-v4-pro"}`)
	if cfg := s.dshLLMConfig(); cfg.Effort != "" {
		t.Fatalf("旧目录没有档位声明时不应猜测默认值：%q", cfg.Effort)
	}
	setTestAgentConfig(t, agentConstant.ConfigKeyDSHSelection, `{"model":"deepseek-flash","effort":"high"}`)
	if _, err = s.resolveDSHSelection("unknown", "high"); err == nil {
		t.Fatal("不应接受未知模型")
	}
	profiles := s.profilesDTO(s.providerProfiles(), agentConstant.AccountProvider, s.llmConfig())
	found := false
	for _, profile := range profiles {
		if profile.Provider == agentConstant.DSHProvider {
			found = profile.BaseURL == agentConstant.DSHAddress && len(profile.Models) == 2 && profile.Model == "deepseek-flash" &&
				profile.Models[0].DefaultEffort == "low" && len(profile.Models[0].Levels) == 3 && len(profile.Models[1].Levels) == 0
		}
	}
	if !found {
		t.Fatalf("设置档案未暴露 DSH 模型：%+v", profiles)
	}
}
