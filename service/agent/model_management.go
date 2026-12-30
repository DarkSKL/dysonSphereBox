package agent

// 文件职责：管理主控模型提供商与已选模型，供设置面板调用。
// 使用：设置面板提交提供商的创建、编辑或删除。
// 边界：编辑不切换连接，删除当前连接回退到账号模型，凭据仅在服务端按地址复用。

import (
	"errors"
	"strings"

	agentConstant "DysonSphereBox/agent/constant"
	agentSettings "DysonSphereBox/agent/settings"
	"DysonSphereBox/core"
	"gorm.io/gorm"
)

// ManageProvider 保存或删除模型连接，供设置面板显式提交。
// 边界：拒绝覆盖同名连接；删除当前提供商时回退到账号模型，无需登录即可删除。
func (s *AgentService) ManageProvider(action string, input ProviderProfileDTO, key string) (SettingsDTO, error) {
	if !s.configBusy.CompareAndSwap(false, true) {
		return SettingsDTO{}, errors.New("正在切换模型或权限，请稍后重试")
	}
	defer s.configBusy.Store(false)
	current, err := s.GetSettings()
	if err != nil {
		return SettingsDTO{}, err
	}
	id, err := s.normalizeProvider(input.Provider)
	if err != nil || id != input.Provider || id == agentConstant.AccountProvider || id == agentConstant.DSHProvider || id == agentConstant.LocalProvider || (action == "create" && (id[0] < 'a' || id[0] > 'z')) {
		return SettingsDTO{}, errors.New("提供商 ID 无效或已保留")
	}
	profiles := s.providerProfiles()
	active := id == current.Provider
	old, exists := profiles[id]
	if active && !exists {
		cfg := s.llmConfig()
		old = agentSettings.Profile{BaseURL: cfg.BaseURL, Model: cfg.Model, APIKey: cfg.APIKey}
		exists = true
	}
	if action == "create" && exists {
		return SettingsDTO{}, errors.New("提供商 ID 已存在")
	}
	if action != "create" && !exists {
		return SettingsDTO{}, errors.New("提供商已不存在")
	}
	switch action {
	case "delete":
		delete(profiles, id)
	case "create", "update":
		url, err := s.normalizeBaseURL(input.BaseURL, false)
		if err != nil {
			return SettingsDTO{}, err
		}
		key = strings.TrimSpace(key)
		if len(key) > 4096 || input.Timeout < 0 || input.Timeout > 3600 || strings.TrimSpace(input.Label) == "" || len(input.Models) == 0 {
			return SettingsDTO{}, errors.New("请检查名称、密钥、超时并至少添加一个模型")
		}
		next := agentSettings.Profile{Label: strings.TrimSpace(input.Label), Preset: input.Preset, BaseURL: url, Models: input.Models, Timeout: input.Timeout, APIKey: key, Efforts: map[string]string{}}
		same := agentSettings.SameBaseURL(old.BaseURL, url)
		if key == "" && same {
			next.APIKey = old.APIKey
		}
		seen := map[string]bool{}
		for i := range next.Models {
			item := &next.Models[i]
			item.ID = strings.TrimSpace(item.ID)
			item.Label = strings.TrimSpace(item.Label)
			if item.ID == "" || len(item.ID) > 200 || seen[item.ID] {
				return SettingsDTO{}, errors.New("模型 ID 不能为空、重复或超过 200 字节")
			}
			seen[item.ID] = true
			for level, value := range item.Levels {
				switch level {
				case "none", "minimal", "low", "medium", "high", "xhigh", "max":
				default:
					return SettingsDTO{}, errors.New("未知思考档位")
				}
				if strings.TrimSpace(value) == "" || len(value) > 64 {
					return SettingsDTO{}, errors.New("请填写有效的思考参数值")
				}
				item.Levels[level] = strings.TrimSpace(value)
			}
			if level := old.Efforts[item.ID]; same && item.Levels[level] != "" {
				next.Efforts[item.ID] = level
			}
		}
		next.Model = old.Model
		if !seen[next.Model] {
			if active && next.Model != "" {
				return SettingsDTO{}, errors.New("请先切换当前使用的模型")
			}
			next.Model = next.Models[0].ID
		}
		if active {
			return s.saveSettings(SaveSettingsRequest{Provider: id, BaseURL: url, APIKey: next.APIKey, Model: next.Model, AllowCommunity: current.AllowCommunity, AllowBlueprintWrite: current.AllowBlueprintWrite, AllowModWrite: current.AllowModWrite, GamePermissionStage: current.GamePermissionStage, AllowMultiplayerWrite: current.AllowMultiplayerWrite}, "", &next)
		}
		profiles[id] = next
	default:
		return SettingsDTO{}, errors.New("未知提供商操作")
	}
	encoded, err := agentSettings.Encode(profiles)
	if err != nil {
		return SettingsDTO{}, err
	}
	if action == "delete" && active {
		err = s.deleteActiveProvider(encoded)
	} else {
		err = s.configUnit(agentConstant.ConfigKeyProviderProfiles).Set(encoded)
	}
	if err != nil {
		return SettingsDTO{}, err
	}
	return s.GetSettings()
}

// deleteActiveProvider 将当前连接回退到账号模型并保存删除后的档案。
// 使用：ManageProvider 持有 configBusy 时调用；边界：事务内清除旧连接字段，保留账号模型选择及其他设置。
func (s *AgentService) deleteActiveProvider(encodedProfiles string) error {
	return core.GLOBAL.DB.Transaction(func(tx *gorm.DB) error {
		if err := s.configUnit(agentConstant.ConfigKeyProviderProfiles).SetWithDB(tx, encodedProfiles); err != nil {
			return err
		}
		for _, key := range []string{agentConstant.ConfigKeyBaseURL, agentConstant.ConfigKeyModel, agentConstant.ConfigKeyAPIKey} {
			if err := s.configUnit(key).SetWithDB(tx, ""); err != nil {
				return err
			}
		}
		return s.configUnit(agentConstant.ConfigKeyProvider).SetWithDB(tx, agentConstant.AccountProvider)
	})
}
