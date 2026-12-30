package agent

// 文件职责：事务保存模型和授权设置。使用：设置页和主控选择器。边界：更新授权后撤销旧能力，不在锁内访问 SQLite。

import (
	agentConstant "DysonSphereBox/agent/constant"
	"DysonSphereBox/agent/localmodel"
	agentSettings "DysonSphereBox/agent/settings"
	agentStore "DysonSphereBox/agent/store"
	"DysonSphereBox/core"
	"DysonSphereBox/helper/system/account"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// SaveSettings 校验并保存模型连接与权限设置。
// 使用：前端设置面板保存时调用；边界：按厂商独立保存档案，APIKey 为空仅在同厂商且 Base URL 未变化时保留旧值，任一写入失败时回滚整组设置。
func (s *AgentService) SaveSettings(req SaveSettingsRequest) (SettingsDTO, error) {
	if !s.configBusy.CompareAndSwap(false, true) {
		return SettingsDTO{}, errors.New("正在切换模型或权限，请稍后重试")
	}
	defer s.configBusy.Store(false)
	return s.saveSettings(req, "", nil)
}

// SelectModel 切换已保存的厂商及模型，供主控选择器使用。地址过期时拒绝切换，密钥与权限沿用后端配置。
func (s *AgentService) SelectModel(provider, baseURL, model, effort string) (SettingsDTO, error) {
	if !s.configBusy.CompareAndSwap(false, true) {
		return SettingsDTO{}, errors.New("正在切换模型或权限，请稍后重试")
	}
	defer s.configBusy.Store(false)
	settings, err := s.GetSettings()
	if err != nil {
		return SettingsDTO{}, err
	}
	if provider == agentConstant.AccountProvider {
		if !account.SessionState().Authenticated {
			return SettingsDTO{}, errors.New("请先登录 DysonSphereBox 账号")
		}
		return s.saveSettings(SaveSettingsRequest{
			Provider: provider, Model: model,
			AllowModWrite: settings.AllowModWrite, GamePermissionStage: settings.GamePermissionStage, AllowCommunity: settings.AllowCommunity,
			AllowBlueprintWrite: settings.AllowBlueprintWrite, AllowMultiplayerWrite: settings.AllowMultiplayerWrite,
		}, effort, nil)
	}
	if provider == agentConstant.DSHProvider {
		if !s.dshAccount.HasCredentials() {
			return SettingsDTO{}, errors.New("请先绑定 DeepSeek 账号")
		}
		return s.saveSettings(SaveSettingsRequest{
			Provider: provider, Model: model,
			AllowModWrite: settings.AllowModWrite, GamePermissionStage: settings.GamePermissionStage, AllowCommunity: settings.AllowCommunity,
			AllowBlueprintWrite: settings.AllowBlueprintWrite, AllowMultiplayerWrite: settings.AllowMultiplayerWrite,
		}, effort, nil)
	}
	if strings.TrimSpace(model) == "" || strings.TrimSpace(baseURL) == "" {
		return SettingsDTO{}, errors.New("请先配置模型服务")
	}
	switch effort {
	case "", "default", "none", "minimal", "low", "medium", "high", "xhigh", "max":
	default:
		return SettingsDTO{}, errors.New("无效的思考等级")
	}
	for _, profile := range settings.Profiles {
		if profile.Provider == provider && agentSettings.SameBaseURL(profile.BaseURL, baseURL) {
			if len(profile.Models) > 0 {
				valid := false
				for _, item := range profile.Models {
					if item.ID == model && (effort == "" || effort == "default" || item.Levels[effort] != "") {
						valid = true
					}
				}
				if !valid {
					return SettingsDTO{}, errors.New("模型或思考等级不在已配置列表中")
				}
			}
			return s.saveSettings(SaveSettingsRequest{
				Provider: provider, BaseURL: profile.BaseURL, Model: model,
				AllowModWrite: settings.AllowModWrite, GamePermissionStage: settings.GamePermissionStage, AllowCommunity: settings.AllowCommunity,
				AllowBlueprintWrite: settings.AllowBlueprintWrite, AllowMultiplayerWrite: settings.AllowMultiplayerWrite,
			}, effort, nil)
		}
	}
	return SettingsDTO{}, errors.New("模型服务配置已变化，请重新打开选择器")
}

// saveSettings 统一保存设置和主控选择。空等级保留原值，显式默认清除该模型的覆盖。
func (s *AgentService) saveSettings(req SaveSettingsRequest, effort string, edited *agentSettings.Profile) (SettingsDTO, error) {
	if core.GLOBAL.DB == nil {
		return SettingsDTO{}, errors.New("数据库尚未就绪")
	}
	provider, err := s.normalizeProvider(req.Provider)
	if err != nil {
		return SettingsDTO{}, err
	}
	baseURL := ""
	if provider == agentConstant.DSHProvider {
		baseURL = agentConstant.DSHAddress
	} else if provider != agentConstant.AccountProvider {
		baseURL, err = s.normalizeBaseURL(req.BaseURL, true)
		if err != nil {
			return SettingsDTO{}, err
		}
	}
	modelName := strings.TrimSpace(req.Model)
	if provider == agentConstant.LocalProvider {
		root, err := localmodel.Root()
		if err != nil {
			return SettingsDTO{}, err
		}
		if err = localmodel.CheckModel(root, modelName); err != nil {
			return SettingsDTO{}, err
		}
		baseURL, req.APIKey, effort = agentConstant.LocalAddress, "", ""
	}
	if len(modelName) > 200 {
		return SettingsDTO{}, errors.New("模型名称过长")
	}
	var accountSelection, dshSelection string
	if provider == agentConstant.AccountProvider {
		if effort == "" {
			effort = req.Effort
		}
		selection, err := s.resolveAccountSelection(modelName, effort)
		if err != nil {
			return SettingsDTO{}, err
		}
		encoded, err := json.Marshal(selection)
		if err != nil {
			return SettingsDTO{}, errors.New("保存账号模型选择失败")
		}
		accountSelection, modelName, req.APIKey = string(encoded), selection.Model, ""
	}
	if provider == agentConstant.DSHProvider {
		if effort == "" {
			effort = req.Effort
		}
		selection, err := s.resolveDSHSelection(modelName, effort)
		if err != nil {
			return SettingsDTO{}, err
		}
		encoded, err := json.Marshal(selection)
		if err != nil {
			return SettingsDTO{}, errors.New("保存 DeepSeek 模型选择失败")
		}
		dshSelection, modelName, req.APIKey = string(encoded), selection.Model, ""
	}
	apiKeyInput := strings.TrimSpace(req.APIKey)
	if len(apiKeyInput) > 4096 {
		return SettingsDTO{}, errors.New("API Key 过长")
	}
	oldCfg := s.llmConfig()
	oldProvider := s.activeProvider()
	stage, err := s.requestedStage(req.GamePermissionStage)
	if err != nil {
		return SettingsDTO{}, err
	}
	storedProfiles := s.providerProfiles()
	profiles := agentSettings.Clone(storedProfiles)
	// 先同步旧激活厂商的档案，再切换或覆盖目标厂商，避免切换后丢失原厂商配置。
	if oldProvider != agentConstant.AccountProvider && oldProvider != agentConstant.DSHProvider && oldProvider != agentConstant.LocalProvider && (oldCfg.BaseURL != "" || oldCfg.Model != "" || oldCfg.APIKey != "") {
		old := profiles[oldProvider]
		old.BaseURL, old.Model, old.APIKey = oldCfg.BaseURL, oldCfg.Model, oldCfg.APIKey
		profiles[oldProvider] = old
	}
	if edited != nil {
		profiles[provider] = *edited
	}
	apiKey := apiKeyInput
	delete(profiles, agentConstant.AccountProvider)
	delete(profiles, agentConstant.DSHProvider)
	if apiKey == "" && provider != agentConstant.AccountProvider && provider != agentConstant.DSHProvider {
		if profile, ok := profiles[provider]; ok && agentSettings.SameBaseURL(profile.BaseURL, baseURL) {
			apiKey = profile.APIKey
		}
	}
	efforts := profiles[provider].Efforts
	if !agentSettings.SameBaseURL(profiles[provider].BaseURL, baseURL) {
		efforts = nil
	}
	if effort == "default" {
		delete(efforts, modelName)
	} else if effort != "" {
		if efforts == nil {
			efforts = map[string]string{}
		}
		efforts[modelName] = effort
	}
	if provider != agentConstant.AccountProvider && provider != agentConstant.DSHProvider && provider != agentConstant.LocalProvider {
		profile := profiles[provider]
		profile.Efforts, profile.BaseURL, profile.Model, profile.APIKey = efforts, baseURL, modelName, apiKey
		profiles[provider] = profile
	}
	profilesEncoded, err := agentSettings.Encode(profiles)
	if err != nil {
		return SettingsDTO{}, fmt.Errorf("序列化模型服务配置失败：%w", err)
	}
	writes := map[string]string{
		agentConstant.ConfigKeyProvider: provider, agentConstant.ConfigKeyProviderProfiles: profilesEncoded,
		agentConstant.ConfigKeyBaseURL: baseURL, agentConstant.ConfigKeyModel: modelName, agentConstant.ConfigKeyAPIKey: apiKey,
		agentConstant.ConfigKeyAllowModWrite:         strconv.FormatBool(req.AllowModWrite),
		agentConstant.ConfigKeyGamePermissionStage:   string(stage),
		agentConstant.ConfigKeyAllowBlueprintWrite:   strconv.FormatBool(req.AllowBlueprintWrite),
		agentConstant.ConfigKeyAllowMultiplayerWrite: strconv.FormatBool(req.AllowMultiplayerWrite),
		agentConstant.ConfigKeyAllowCommunity:        strconv.FormatBool(req.AllowCommunity),
	}
	if accountSelection != "" {
		writes[accountModelSelectionKey] = accountSelection
	}
	if dshSelection != "" {
		writes[agentConstant.ConfigKeyDSHSelection] = dshSelection
	}
	if err := agentStore.SaveSettings(writes); err != nil {
		return SettingsDTO{}, fmt.Errorf("保存设置失败：%w", err)
	}
	s.permissionVersion.Add(1)
	s.clearPromptCache()
	s.policyChanged()
	s.mu.Lock()
	s.lastError = ""
	s.mu.Unlock()
	return s.settingsFromConfig(s.llmConfig()), nil
}
