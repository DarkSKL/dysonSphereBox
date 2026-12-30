package agent

// 文件职责：管理 DeepSeek Harness 账号渠道的模型清单、选择持久化与推理连接配置。
// 使用：模型管理页、模型选择器和会话运行；边界：不保存账号凭证，鉴权头每次由官方组件临时解析。

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/helper/agent/dsh"
	"DysonSphereBox/helper/agent/llm"
	agentSettings "DysonSphereBox/helper/agent/settings"
)

// dshModelSelection 职责：保存账号渠道当前模型与思考档位；使用：配置回显与请求构造；边界：不持有凭证。
type dshModelSelection struct {
	Model  string `json:"model"`
	Effort string `json:"effort"`
}

// dshRequestError 职责：向模型客户端传递固定的连接提示；使用：鉴权解析失败；边界：不包含原始错误或凭据。
type dshRequestError string

func (e dshRequestError) Error() string        { return string(e) }
func (e dshRequestError) PlainMessage() string { return string(e) }

// DSHModels 职责：通过官方账号组件获取可用模型并缓存；使用：绑定后获取模型列表；边界：未绑定不启动远程请求。
func (s *AgentService) DSHModels() ([]dsh.Model, error) {
	models, err := s.dshAccount.Models()
	if err != nil {
		return nil, err
	}
	if models == nil {
		models = []dsh.Model{}
	}
	encoded, err := json.Marshal(models)
	if err != nil {
		return nil, errors.New("保存 DeepSeek 模型列表失败")
	}
	if err := s.configUnit(agentConstant.ConfigKeyDSHModels).Set(string(encoded)); err != nil {
		return nil, errors.New("保存 DeepSeek 模型列表失败，请检查配置数据库")
	}
	return models, nil
}

// dshCachedModels 职责：读取最近缓存的模型清单；使用：设置回显和选择校验；边界：损坏配置返回空列表。
func (s *AgentService) dshCachedModels() []dsh.Model {
	raw := s.readConfig(agentConstant.ConfigKeyDSHModels)
	if raw == "" {
		return nil
	}
	var models []dsh.Model
	if json.Unmarshal([]byte(raw), &models) != nil {
		return nil
	}
	result := make([]dsh.Model, 0, len(models))
	for _, model := range models {
		model.ID = strings.TrimSpace(model.ID)
		if model.ID != "" {
			result = append(result, model)
		}
	}
	return result
}

// dshModelOptions 职责：将缓存模型转换为档案模型项；使用：模型选择器展示；边界：仅展示目录声明的档位。
func dshModelOptions(models []dsh.Model) []agentSettings.ModelOption {
	result := make([]agentSettings.ModelOption, 0, len(models))
	for _, model := range models {
		label := strings.TrimSpace(model.Name)
		if label == "" {
			label = model.ID
		}
		levels := make(map[string]string, len(model.SupportedEfforts))
		for _, effort := range model.SupportedEfforts {
			levels[effort] = effort
		}
		result = append(result, agentSettings.ModelOption{
			ID: model.ID, Label: label, Levels: levels, DefaultEffort: model.DefaultEffort,
		})
	}
	return result
}

// dshSelection 职责：读取当前保存的账号渠道模型选择；使用：配置回显和推理构造；边界：无选择时返回空模型。
func (s *AgentService) dshSelection() dshModelSelection {
	var selection dshModelSelection
	_ = json.Unmarshal([]byte(s.readConfig(agentConstant.ConfigKeyDSHSelection)), &selection)
	selection.Model = strings.TrimSpace(selection.Model)
	selection.Effort = strings.TrimSpace(selection.Effort)
	return selection
}

// resolveDSHSelection 职责：校验模型与档位；使用：保存和切换模型；边界：必须命中已获取的模型清单。
func (s *AgentService) resolveDSHSelection(model, effort string) (dshModelSelection, error) {
	model, effort = strings.TrimSpace(model), strings.TrimSpace(effort)
	models := s.dshCachedModels()
	if len(models) == 0 {
		return dshModelSelection{}, errors.New("请先获取 DeepSeek 模型列表")
	}
	if model == "" {
		return dshModelSelection{}, errors.New("请选择 DeepSeek 模型")
	}
	for _, item := range models {
		if item.ID != model {
			continue
		}
		switch effort {
		case "":
			previous := s.dshSelection()
			if model == previous.Model && slices.Contains(item.SupportedEfforts, previous.Effort) {
				effort = previous.Effort
			}
		case "default":
			effort = ""
		default:
			if !slices.Contains(item.SupportedEfforts, effort) {
				return dshModelSelection{}, errors.New("模型不支持所选思考等级")
			}
		}
		return dshModelSelection{Model: model, Effort: effort}, nil
	}
	return dshModelSelection{}, errors.New("模型已停用或不可用，请刷新模型列表后重选")
}

// dshLLMConfig 职责：构造账号渠道推理配置；使用：设置回显与会话启动；边界：API Key 始终为空，授权头按请求临时注入。
func (s *AgentService) dshLLMConfig() llm.Config {
	selection := s.dshSelection()
	cfg := llm.Config{
		BaseURL:          agentConstant.DSHAddress,
		Model:            selection.Model,
		Protocol:         llm.ProtocolAnthropic,
		ReasoningProfile: llm.ReasoningProfileDeepSeekMessages,
		TimeoutSeconds:   310,
		Request:          s.dshRequest,
	}
	for _, item := range s.dshCachedModels() {
		if item.ID != selection.Model {
			continue
		}
		cfg.MaxTokens = item.MaxOutputTokens
		if slices.Contains(item.SupportedEfforts, selection.Effort) {
			cfg.Effort = selection.Effort
		} else if slices.Contains(item.SupportedEfforts, item.DefaultEffort) {
			cfg.Effort = item.DefaultEffort
		}
		break
	}
	return cfg
}

// dshRequest 职责：为模型请求临时附加官方账号头并转发；使用：Messages 请求发送；边界：只向固定官方地址发送，失败不改写本地凭证缓存。
func (s *AgentService) dshRequest(request *http.Request) (*http.Response, error) {
	if request == nil || request.URL == nil {
		return nil, dshRequestError("DeepSeek 模型请求地址无效")
	}
	headers, err := s.dshAccount.Auth(request.URL.String())
	if err != nil {
		return nil, dshRequestError(err.Error())
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	request.Header.Set("User-Agent", "deepseek-harness/0.4.0-rc.2 (+https://github.com/deepseek-ai/deepseek-harness)")
	response, err := http.DefaultClient.Do(request)
	if err == nil && response != nil && response.StatusCode == http.StatusUnauthorized {
		endpoint := request.URL.String()
		go s.dshAccount.Reject(endpoint)
	}
	return response, err
}
