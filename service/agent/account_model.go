package agent

// 文件职责：校验并保存账号模型选项，为推理构造公开模型所需的配置。
// 使用：SaveSettings、SelectModel 和启动会话。
// 边界：独立于第三方厂商档案，仅记录公开选项，账号凭据由专用传输持有。

import (
	"encoding/json"
	"errors"
	"strings"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/helper/agent/llm"
	"DysonSphereBox/helper/system/account"
)

// accountModelSelectionKey 职责：定位账号模型选项；使用：读取与保存选择；边界：不写进 ProviderProfiles。
const accountModelSelectionKey = "AccountModelSelection"

// accountModelSelection 职责：持久化模型、公开思考选项和服务器作用域；使用：回显选项和重建 LLM 配置；边界：不持有凭据。
type accountModelSelection struct {
	BaseURL          string `json:"baseUrl"`
	Model            string `json:"model"`
	Effort           string `json:"effort"`
	ThinkingProtocol string `json:"thinkingProtocol"`
	DisableThinking  bool   `json:"disableThinking"`
}

// accountSelection 职责：恢复当前服务器的选择；使用：配置回显和推理；边界：无选择、换服或无效配置均回到 auto。
func (s *AgentService) accountSelection(baseURL string) accountModelSelection {
	var selection accountModelSelection
	if json.Unmarshal([]byte(s.readConfig(accountModelSelectionKey)), &selection) != nil || selection.BaseURL != baseURL || selection.Model == "" {
		return accountModelSelection{BaseURL: baseURL, Model: agentConstant.AccountModel, ThinkingProtocol: llm.ThinkingNone}
	}
	return selection
}

// resolveAccountSelection 职责：根据当前服务端目录校验模型和档位；使用：两个账号设置入口；边界：旧占位名仍使用服务端默认模型，auto 协议按模型编码推导思考协议并兜底标准档位。
func (s *AgentService) resolveAccountSelection(model, effort string) (accountModelSelection, error) {
	model, effort = strings.TrimSpace(model), strings.TrimSpace(effort)
	baseURL := account.AccountAIBaseURL()
	previous := s.accountSelection(baseURL)
	auto := model == "" || model == "auto" || model == agentConstant.AccountModel
	if auto {
		model = agentConstant.AccountModel
	}
	if effort == "" && model == previous.Model {
		effort = previous.Effort
	}
	if effort == "default" {
		effort = ""
	}
	selected := accountModelSelection{BaseURL: baseURL, Model: model, ThinkingProtocol: llm.ThinkingNone}
	if auto && effort == "" {
		return selected, nil
	}
	catalog, err := s.GetAccountAIModels()
	if err != nil {
		return accountModelSelection{}, err
	}
	if baseURL != account.AccountAIBaseURL() {
		return accountModelSelection{}, errors.New("账号服务器已切换，请重新选择模型")
	}
	if !catalog.Enabled {
		return accountModelSelection{}, errors.New("账号 AI 暂未开放，请切换其他模型")
	}
	code := model
	if auto {
		code = catalog.DefaultModel
	}
	for _, entry := range catalog.Models {
		if entry.Code != code {
			continue
		}
		protocol := strings.ToLower(strings.TrimSpace(entry.ThinkingProtocol))
		if entry.SupportsThinking {
			switch protocol {
			case llm.ThinkingDeepSeek, llm.ThinkingReasoningEffort:
				selected.ThinkingProtocol = protocol
			case "auto":
				if strings.Contains(strings.ToLower(entry.Code), "deepseek") {
					selected.ThinkingProtocol = llm.ThinkingDeepSeek
				} else {
					selected.ThinkingProtocol = llm.ThinkingReasoningEffort
				}
			}
		}
		if effort != "" {
			if selected.ThinkingProtocol == llm.ThinkingNone {
				return accountModelSelection{}, errors.New("模型不支持所选思考等级")
			}
			var mapped string
			if len(entry.AllowedEfforts) > 0 {
				mapped = strings.TrimSpace(entry.AllowedEfforts[effort])
			} else if protocol == "auto" {
				switch effort {
				case "low", "medium", "high", "none":
					mapped = effort
				}
			}
			if mapped == "" {
				return accountModelSelection{}, errors.New("模型不支持所选思考等级")
			}
			selected.Effort = effort
			selected.DisableThinking = strings.EqualFold(mapped, "none")
		}
		return selected, nil
	}
	return accountModelSelection{}, errors.New("模型已停用或不可用，请刷新模型列表后重选")
}

// accountLLMConfig 职责：还原账号模型公开参数；使用：设置回显及绑定认证传输前；边界：API Key 始终为空。
func (s *AgentService) accountLLMConfig(baseURL string) llm.Config {
	selection := s.accountSelection(baseURL)
	profile := llm.ReasoningProfileNone
	switch selection.ThinkingProtocol {
	case llm.ThinkingDeepSeek:
		profile = llm.ReasoningProfileDeepSeek
	case llm.ThinkingReasoningEffort:
		profile = llm.ReasoningProfileOpenAI
	}
	return llm.Config{
		BaseURL: baseURL, Model: selection.Model, Effort: selection.Effort,
		ThinkingProtocol: selection.ThinkingProtocol, ReasoningProfile: profile,
		DisableThinking: selection.DisableThinking, TimeoutSeconds: 310,
	}
}
