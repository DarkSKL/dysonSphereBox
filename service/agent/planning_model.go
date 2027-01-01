package agent

// 文件职责：管理 Global 独立模型槽和对话模型回退。
// 使用：设置保存模型引用，规划启动时复用现有连接解析与本地模型借用。边界：槽位不含密钥，已指定但失效的服务绝不静默换用其他额度。

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	a "DysonSphereBox/agent/constant"
	"DysonSphereBox/agent/llm"
	"DysonSphereBox/agent/localmodel"
	settings "DysonSphereBox/agent/settings"
	"DysonSphereBox/helper/system/account"
)

// PlanningModelDTO 职责：描述规划模型引用；使用：读取槽位；边界：两个空值表示跟随当前对话模型。
type PlanningModelDTO struct {
	Provider string `json:"provider"` // 已配置服务的标识。
	Model    string `json:"model"`    // 绑定的模型标识。
}

// planningSlot 职责：将模型绑定到已配置的服务地址；使用：启动时复核地址和模型；边界：只记录引用和公开思考参数。
type planningSlot struct {
	PlanningModelDTO
	Endpoint string                `json:"endpoint"`          // 复核配置地址，禁止跨服务复用槽位。
	Account  accountModelSelection `json:"account,omitempty"` // 账号模型的公开选项。
}

// planningSlot 职责：读取规划槽；使用：设置与启动；边界：区分未配置和配置损坏，防止意外回退。
func (s *AgentService) planningSlot() (planningSlot, error) {
	return s.modelSlot(a.ConfigKeyPlanningModel)
}

// modelSlot 职责：读取指定模型槽；使用：规划和旁路各有独立键；边界：只返回显式配置，不代选模型。
func (s *AgentService) modelSlot(key string) (planningSlot, error) {
	var slot planningSlot
	raw, err := s.configUnit(key).Get()
	if err != nil || strings.TrimSpace(raw) == "" {
		return slot, err
	}
	if json.Unmarshal([]byte(raw), &slot) != nil || slot.Provider == "" || slot.Model == "" || slot.Endpoint == "" {
		return planningSlot{}, errors.New("规划模型配置无效，请重新选择")
	}
	return slot, nil
}

// GetPlanningModel 职责：读取显式模型槽位；使用：设置回显；边界：不暴露地址、密钥或令牌。
func (s *AgentService) GetPlanningModel() (PlanningModelDTO, error) {
	slot, err := s.planningSlot()
	return slot.PlanningModelDTO, err
}

// SetPlanningModel 职责：选择已配置厂商的模型；使用：传两个空字符串恢复跟随；边界：不改动前台模型、密钥或授权。
func (s *AgentService) SetPlanningModel(provider, model string) error {
	return s.saveModelSlot(a.ConfigKeyPlanningModel, provider, model)
}

// saveModelSlot 职责：校验并保存显式模型引用；使用：槽位设置；边界：伴随槽永不接受托管账号模型。
func (s *AgentService) saveModelSlot(key, provider, model string) error {
	provider, model = strings.TrimSpace(provider), strings.TrimSpace(model)
	if key == a.ConfigKeyCompanionModel && provider == a.AccountProvider {
		return errors.New("伴随仅支持已配置的独立服务或本地模型")
	}
	if !s.configBusy.CompareAndSwap(false, true) {
		return errors.New("正在切换模型配置")
	}
	defer s.configBusy.Store(false)
	unit := s.configUnit(key)
	if provider == "" && model == "" {
		return unit.Set("")
	}
	if provider == "" || model == "" {
		return errors.New("请同时选择服务与模型")
	}
	slot := planningSlot{PlanningModelDTO: PlanningModelDTO{Provider: provider, Model: model}}
	if provider == a.AccountProvider {
		selection, err := s.resolveAccountSelection(model, "")
		if err != nil {
			return err
		}
		slot.Endpoint, slot.Account, slot.Model = selection.BaseURL, selection, selection.Model
	} else {
		profile, err := s.planningProfile(slot)
		if err != nil {
			return err
		}
		slot.Endpoint = profile.BaseURL
	}
	raw, err := json.Marshal(slot)
	if err != nil {
		return err
	}
	return unit.Set(string(raw))
}

// planningProfile 职责：从既有档案校验模型引用；使用：保存和运行时；边界：禁止使用未安装的本地模型或跨地址复用密钥。
func (s *AgentService) planningProfile(slot planningSlot) (settings.Profile, error) {
	if slot.Provider == a.LocalProvider {
		root, err := localmodel.Root()
		if err != nil || !slices.Contains(localmodel.Models(root), slot.Model) {
			return settings.Profile{}, errors.New("规划所需本地模型未安装")
		}
		return settings.Profile{BaseURL: a.LocalAddress, Model: slot.Model}, nil
	}
	profile := s.providerProfiles()[slot.Provider]
	if profile.BaseURL == "" && slot.Provider == s.activeProvider() {
		cfg := s.llmConfig()
		profile = settings.Profile{BaseURL: cfg.BaseURL, Model: cfg.Model, APIKey: cfg.APIKey}
	}
	known := len(profile.Models) == 0 && profile.Model == slot.Model || slices.ContainsFunc(profile.Models, func(m settings.ModelOption) bool { return m.ID == slot.Model })
	if profile.BaseURL == "" || !known || slot.Endpoint != "" && !settings.SameBaseURL(slot.Endpoint, profile.BaseURL) {
		return settings.Profile{}, errors.New("规划模型或服务已变更，请重新选择")
	}
	return profile, nil
}

// borrowPlanningModel 职责：按显式槽位构造独立连接，空槽回退当前对话；使用：Global 的受限上下文；边界：借用本地模型后由调用方释放，不接收来自工具参数的模型设置。
func (s *AgentService) borrowPlanningModel(ctx context.Context) (llm.Config, func(), error) {
	slot, err := s.planningSlot()
	if err != nil {
		return llm.Config{}, nil, err
	}
	var model runModel
	switch slot.Provider {
	case "":
		model, err = s.snapshotRunModel()
	case a.AccountProvider:
		base, send, connErr := account.AccountAIConnection()
		if connErr != nil || base != slot.Endpoint || slot.Account.BaseURL != base || slot.Account.Model != slot.Model {
			return llm.Config{}, nil, errors.New("规划账号连接已失效")
		}
		name := slot.Model
		if name == a.AccountModel {
			name = "auto"
		}
		model = runModel{provider: a.AccountProvider, config: llm.Config{BaseURL: base, Request: send, Model: name, Effort: slot.Account.Effort, ThinkingProtocol: slot.Account.ThinkingProtocol, DisableThinking: slot.Account.DisableThinking}}
	default:
		return s.borrowSelectedModel(ctx, slot)
	}
	if err != nil {
		return llm.Config{}, nil, err
	}
	return s.borrowRunModel(ctx, model)
}

// borrowSelectedModel 职责：借用独立厂商或本地模型；使用：两种非账号槽共用；边界：不选择主模型、不请求账号传输。
func (s *AgentService) borrowSelectedModel(ctx context.Context, slot planningSlot) (llm.Config, func(), error) {
	if slot.Provider == "" || slot.Provider == a.AccountProvider || slot.Model == "" {
		return llm.Config{}, nil, errors.New("未指定独立模型")
	}
	profile, err := s.planningProfile(slot)
	if err != nil {
		return llm.Config{}, nil, err
	}
	cfg := llm.Config{BaseURL: profile.BaseURL, Model: slot.Model, APIKey: profile.APIKey}
	if cfg.APIKey == "" {
		cfg.APIKey = profile.EnvironmentKey()
	}
	return s.borrowRunModel(ctx, runModel{provider: slot.Provider, config: s.withProfile(slot.Provider, profile, cfg)})
}
