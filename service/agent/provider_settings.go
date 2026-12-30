package agent

// 文件职责：实现 AgentService 的多厂商模型服务配置、模型列表获取与单独切换模型工作流。
// 使用：设置页、主控输入框模型下拉与既有设置读写方法调用；边界：不直接实现 UI、不持久化明文密钥到前端，也不处理会话运行循环。

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	agentConstant "DysonSphereBox/agent/constant"
	"DysonSphereBox/agent/llm"
	"DysonSphereBox/agent/localmodel"
	agentSettings "DysonSphereBox/agent/settings"
	"DysonSphereBox/core"
)

// providerProfiles 读取按厂商保存的连接档案。
// 使用：GetSettings、SaveSettings、ListModels 与 SetModel 内部调用；边界：读取失败或 JSON 损坏时返回空映射，不在这里报错。
func (s *AgentService) providerProfiles() agentSettings.Profiles {
	return agentSettings.Parse(s.readConfig(agentConstant.ConfigKeyProviderProfiles))
}

// activeProvider 读取当前激活的厂商标识。
// 使用：状态回显、设置保存与模型切换；边界：空值回退为 custom，保持旧配置兼容。
func (s *AgentService) activeProvider() string {
	provider := strings.TrimSpace(s.readConfig(agentConstant.ConfigKeyProvider))
	if provider == "" {
		if s.readConfig(agentConstant.ConfigKeyBaseURL) == "" && s.readConfig(agentConstant.ConfigKeyModel) == "" && s.readConfig(agentConstant.ConfigKeyAPIKey) == "" {
			return agentConstant.AccountProvider
		}
		return agentConstant.DefaultProviderID
	}
	return provider
}

// normalizeProvider 校验并规范化厂商标识。
// 使用：SaveSettings、ListModels 与 SetModel 内部调用；边界：只接受 1-64 位小写字母、数字、下划线和短横线，空值回退当前激活厂商。
func (s *AgentService) normalizeProvider(raw string) (string, error) {
	provider := strings.TrimSpace(raw)
	if provider == "" {
		provider = s.activeProvider()
	}
	if len(provider) > 64 {
		return "", errors.New("服务厂商标识过长")
	}
	for _, r := range provider {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return "", errors.New("服务厂商标识只能包含小写字母、数字、下划线和短横线")
	}
	if provider == "" {
		return "", errors.New("服务厂商标识不能为空")
	}
	return provider, nil
}

// normalizeBaseURL 校验并规范化模型接口地址。
// 使用：SaveSettings 与 ListModels 内部调用；边界：允许为空仅在设置保存时使用；非空地址只接受 http/https 与主机名。
func (s *AgentService) normalizeBaseURL(raw string, allowEmpty bool) (string, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(raw), "/")
	if baseURL == "" {
		if allowEmpty {
			return "", nil
		}
		return "", errors.New("Base URL 不能为空")
	}
	if len(baseURL) > 500 {
		return "", errors.New("Base URL 过长")
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", errors.New("Base URL 必须是合法的 http 或 https 地址")
	}
	return baseURL, nil
}

// resolvedAPIKey 解析本次模型列表请求使用的密钥。
// 使用：ListModels 在请求头构造前调用；边界：优先使用显式输入的密钥；留空时仅复用同一厂商且 Base URL 相同的已保存密钥，避免跨厂商泄露。
func (s *AgentService) resolvedAPIKey(provider, baseURL, explicit string) string {
	if key := strings.TrimSpace(explicit); key != "" {
		return key
	}
	profiles := s.providerProfiles()
	if profile, ok := profiles[provider]; ok && agentSettings.SameBaseURL(profile.BaseURL, baseURL) {
		if profile.APIKey == "" {
			return profile.EnvironmentKey()
		}
		if key := strings.TrimSpace(profile.APIKey); key != "" {
			return key
		}
	}
	cfg := s.llmConfig()
	if provider == s.activeProvider() && agentSettings.SameBaseURL(cfg.BaseURL, baseURL) {
		return strings.TrimSpace(cfg.APIKey)
	}
	return ""
}

// profilesDTO 将厂商档案映射转换为脱敏摘要列表。
// 使用：settingsFromConfig 组装前端设置回显；边界：只返回是否已保存密钥，不返回密钥内容，并按厂商标识排序保证稳定输出。
func (s *AgentService) profilesDTO(profiles agentSettings.Profiles, activeProvider string, cfg llm.Config) []ProviderProfileDTO {
	display := agentSettings.Clone(profiles)
	delete(display, agentConstant.AccountProvider)
	delete(display, agentConstant.DSHProvider)
	if _, ok := display[activeProvider]; activeProvider != agentConstant.AccountProvider && activeProvider != agentConstant.DSHProvider && !ok && (cfg.BaseURL != "" || cfg.Model != "" || cfg.APIKey != "") {
		display[activeProvider] = agentSettings.Profile{
			BaseURL: cfg.BaseURL,
			Model:   cfg.Model,
			APIKey:  cfg.APIKey,
		}
	}
	delete(display, agentConstant.LocalProvider)
	if root, err := localmodel.Root(); err == nil {
		local := agentSettings.Profile{Label: "本地模型", BaseURL: agentConstant.LocalAddress}
		for _, name := range localmodel.Models(root) {
			local.Models = append(local.Models, agentSettings.ModelOption{ID: name})
		}
		if len(local.Models) > 0 {
			display[agentConstant.LocalProvider] = local
		}
	}
	if models := s.dshCachedModels(); len(models) > 0 {
		selection := s.dshSelection()
		model := selection.Model
		if model == "" {
			model = models[0].ID
		}
		dshProfile := agentSettings.Profile{
			Label: "DeepSeek Harness", BaseURL: agentConstant.DSHAddress, Model: model,
			Models: dshModelOptions(models),
		}
		for _, item := range dshProfile.Models {
			if item.ID == selection.Model && item.Levels[selection.Effort] != "" {
				dshProfile.Efforts = map[string]string{selection.Model: selection.Effort}
				break
			}
		}
		display[agentConstant.DSHProvider] = dshProfile
	}
	providers := make([]string, 0, len(display))
	for provider := range display {
		providers = append(providers, provider)
	}
	sort.Strings(providers)
	result := make([]ProviderProfileDTO, 0, len(providers))
	for _, provider := range providers {
		profile := display[provider]
		result = append(result, ProviderProfileDTO{
			Label: profile.Label, Preset: profile.Preset, Models: profile.Models, Timeout: profile.Timeout, Environment: profile.EnvironmentKey() != "",
			Efforts:   profile.Efforts,
			Provider:  provider,
			BaseURL:   profile.BaseURL,
			Model:     profile.Model,
			HasAPIKey: strings.TrimSpace(profile.APIKey) != "",
		})
	}
	return result
}

// ListModels 获取指定模型服务的可用模型列表。
// 使用：AI 设置页“获取模型列表”和主控模型选择器刷新菜单调用；边界：只支持 OpenAI 兼容 GET /models，APIKey 为空时按同厂商同地址规则尝试复用已保存密钥，不持久化列表。
func (s *AgentService) ListModels(req ListModelsRequest) (ModelListDTO, error) {
	provider, err := s.normalizeProvider(req.Provider)
	if err != nil {
		return ModelListDTO{}, err
	}
	if provider == agentConstant.DSHProvider {
		models, err := s.DSHModels()
		if err != nil {
			return ModelListDTO{}, err
		}
		result := make([]string, 0, len(models))
		for _, model := range models {
			result = append(result, model.ID)
		}
		return ModelListDTO{Models: result}, nil
	}
	baseURL, err := s.normalizeBaseURL(req.BaseURL, false)
	if err != nil {
		return ModelListDTO{}, err
	}
	apiKey := s.resolvedAPIKey(provider, baseURL, req.APIKey)
	if apiKey == "" {
		apiKey = (agentSettings.Profile{Preset: req.Preset, BaseURL: baseURL}).EnvironmentKey()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	models, err := llm.ListModels(ctx, baseURL, apiKey)
	if err != nil {
		return ModelListDTO{}, err
	}
	if models == nil {
		models = []string{}
	}
	return ModelListDTO{Models: models}, nil
}

// SetModel 只切换当前全局模型并同步当前厂商档案。
// 使用：主控或会话输入框的模型列表选择调用；边界：要求模型服务和模型名称已配置，不修改 API Key、Base URL 与工具权限，下一次提问使用新模型。
func (s *AgentService) SetModel(model string) (SettingsDTO, error) {
	if !s.configBusy.CompareAndSwap(false, true) {
		return SettingsDTO{}, errors.New("正在切换模型或权限，请稍后重试")
	}
	defer s.configBusy.Store(false)
	if core.GLOBAL.DB == nil {
		return SettingsDTO{}, errors.New("数据库尚未就绪")
	}
	if s.activeProvider() == agentConstant.LocalProvider {
		return SettingsDTO{}, errors.New("请通过本地模型列表切换")
	}
	if s.activeProvider() == agentConstant.AccountProvider {
		return SettingsDTO{}, errors.New("账号模型不可编辑")
	}
	if s.activeProvider() == agentConstant.DSHProvider {
		return SettingsDTO{}, errors.New("请通过模型列表切换 DeepSeek 模型")
	}
	modelName := strings.TrimSpace(model)
	if modelName == "" {
		return SettingsDTO{}, errors.New("模型名称不能为空")
	}
	if len(modelName) > 200 {
		return SettingsDTO{}, errors.New("模型名称过长")
	}
	cfg := s.llmConfig()
	if strings.TrimSpace(cfg.BaseURL) == "" {
		return SettingsDTO{}, errors.New("请先配置模型服务")
	}
	provider := s.activeProvider()
	profiles := s.providerProfiles()
	profile, ok := profiles[provider]
	if !ok {
		profile = agentSettings.Profile{BaseURL: cfg.BaseURL, Model: cfg.Model, APIKey: cfg.APIKey}
	}
	profile.Model = modelName
	profiles[provider] = profile
	encoded, err := agentSettings.Encode(profiles)
	if err != nil {
		return SettingsDTO{}, fmt.Errorf("保存模型服务配置失败：%w", err)
	}
	if err := s.configUnit(agentConstant.ConfigKeyModel).Set(modelName); err != nil {
		return SettingsDTO{}, fmt.Errorf("保存模型名称失败：%w", err)
	}
	if err := s.configUnit(agentConstant.ConfigKeyProviderProfiles).Set(encoded); err != nil {
		_ = s.configUnit(agentConstant.ConfigKeyModel).Set(cfg.Model)
		return SettingsDTO{}, fmt.Errorf("保存模型服务配置失败：%w", err)
	}
	return s.settingsFromConfig(s.llmConfig()), nil
}
