package llm

// 文件职责：以 OpenAI /models 默认结构解析模型目录，并维护不同模型扩展字段的格式注册表。
// 使用：DeepSeek Harness 模型列表等需要模型能力元数据的调用方；边界：不发起网络请求、不保存配置、不读取凭据。

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// ModelInfo 描述标准化后的单个模型目录条目；使用：模型选择、档位校验与请求参数构造；边界：只包含公开元数据。
type ModelInfo struct {
	// ID 职责：请求模型标识；使用：模型路由与选择；边界：非空。
	ID string `json:"id"`
	// Name 职责：模型展示名称；使用：选择器；边界：为空时回退 ID。
	Name string `json:"name"`
	// Description 职责：模型说明；使用：选择器提示；边界：可为空。
	Description string `json:"description"`
	// ContextWindow 职责：上下文窗口；使用：能力记录；边界：零表示未声明。
	ContextWindow int `json:"contextWindow"`
	// MaxOutputTokens 职责：最大输出令牌数；使用：请求输出上限；边界：零表示使用默认上限。
	MaxOutputTokens int `json:"maxOutputTokens"`
	// SupportedEfforts 职责：可选思考档位；使用：选择与校验；边界：为空表示服务未声明档位。
	SupportedEfforts []string `json:"supportedEfforts"`
	// DefaultEffort 职责：默认思考档位；使用：默认选择与推理；边界：为空表示服务未声明默认档位。
	DefaultEffort string `json:"defaultEffort"`
}

// ModelCatalogOptions 描述模型目录解析上下文；使用：调用方提供来源信息；边界：只影响格式匹配，不做持久化。
type ModelCatalogOptions struct {
	// Provider 职责：模型来源标识；使用：将来按来源注册格式；边界：可为空。
	Provider string
}

// modelCatalogFormat 描述一种模型条目格式适配器；使用：默认 OpenAI 之外的扩展字段提取；边界：默认字段始终由主流程读取。
type modelCatalogFormat struct {
	// Name 职责：格式名称；使用：诊断与注册顺序；边界：唯一非空。
	Name string
	// Providers 职责：适用的模型来源标识；使用：按来源注册不同格式；边界：为空表示不按来源限定。
	Providers []string
	// ModelPrefixes 职责：适用的模型 ID 前缀；使用：按模型注册不同格式；边界：为空表示不按模型前缀限定。
	ModelPrefixes []string
	// Adapt 职责：读取扩展字段；使用：标准化目录条目；边界：缺失字段保持零值。
	Adapt func(map[string]json.RawMessage, *ModelInfo)
}

// modelCatalogFormats 是模型列表格式注册表；使用：ParseModelCatalog 按模型 ID 匹配；边界：第一项为 OpenAI 默认格式，其后为专用格式。
var modelCatalogFormats = []modelCatalogFormat{
	{Name: "openai", Adapt: adaptOpenAIModelEntry},
	{Name: "deepseek", Providers: []string{"dsh-account"}, ModelPrefixes: []string{"deepseek-"}, Adapt: adaptDeepSeekModelEntry},
}

// ParseModelCatalog 职责：解析 OpenAI /models 默认响应并按注册表适配模型参数；使用：模型列表获取后；边界：缺失 data 或非法 JSON 返回错误。
func ParseModelCatalog(raw []byte, options ModelCatalogOptions) ([]ModelInfo, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, errors.New("模型列表响应为空")
	}
	var payload struct {
		Data json.RawMessage `json:"data"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return nil, errors.New("模型列表响应不是合法 JSON")
	}
	data := strings.TrimSpace(string(payload.Data))
	if data == "" || data == "null" || !strings.HasPrefix(data, "[") {
		return nil, errors.New("模型列表响应缺少 data 字段")
	}
	var entries []json.RawMessage
	if json.Unmarshal(payload.Data, &entries) != nil {
		return nil, errors.New("模型列表响应无法解析 data 数组")
	}
	seen := map[string]struct{}{}
	result := make([]ModelInfo, 0, len(entries))
	for _, rawEntry := range entries {
		entryText := strings.TrimSpace(string(rawEntry))
		if !strings.HasPrefix(entryText, "{") {
			continue
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(rawEntry, &fields) != nil {
			continue
		}
		id := rawCatalogString(fields["id"])
		if id == "" {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		info := ModelInfo{ID: id}
		format := resolveModelCatalogFormat(id, options)
		format.Adapt(fields, &info)
		result = append(result, info)
	}
	if len(result) == 0 {
		return nil, errors.New("模型列表未包含有效模型")
	}
	return result, nil
}

// resolveModelCatalogFormat 职责：按模型前缀选择格式适配器；使用：解析单条模型条目；边界：未命中返回注册表首项 OpenAI 默认格式。
func resolveModelCatalogFormat(modelID string, options ModelCatalogOptions) modelCatalogFormat {
	normalized := strings.ToLower(strings.TrimSpace(modelID))
	provider := strings.ToLower(strings.TrimSpace(options.Provider))
	for _, format := range modelCatalogFormats {
		if len(format.Providers) > 0 && slices.Contains(format.Providers, provider) {
			return format
		}
		for _, prefix := range format.ModelPrefixes {
			if prefix != "" && strings.HasPrefix(normalized, strings.ToLower(prefix)) {
				return format
			}
		}
	}
	return modelCatalogFormats[0]
}

// adaptOpenAIModelEntry 职责：读取 OpenAI 默认模型字段；使用：默认格式；边界：只使用公开的 id 字段。
func adaptOpenAIModelEntry(_ map[string]json.RawMessage, _ *ModelInfo) {}

// adaptDeepSeekModelEntry 职责：读取 DeepSeek 扩展目录字段；使用：deepseek-* 模型；边界：扩展字段缺失时保持默认值。
func adaptDeepSeekModelEntry(fields map[string]json.RawMessage, info *ModelInfo) {
	info.Name = rawCatalogString(fields["name"])
	info.Description = rawCatalogString(fields["description"])
	info.ContextWindow = rawCatalogPositiveInt(fields["context_window"])
	info.MaxOutputTokens = rawCatalogPositiveInt(fields["max_output_tokens"])
	var effort struct {
		SupportedLevels []string `json:"supported_levels"`
		DefaultLevel    string   `json:"default_level"`
	}
	if raw, ok := fields["effort"]; ok && json.Unmarshal(raw, &effort) == nil {
		for _, level := range effort.SupportedLevels {
			level = strings.TrimSpace(level)
			if validEffortLevel(level) && !slices.Contains(info.SupportedEfforts, level) {
				info.SupportedEfforts = append(info.SupportedEfforts, level)
			}
		}
		level := strings.TrimSpace(effort.DefaultLevel)
		if slices.Contains(info.SupportedEfforts, level) {
			info.DefaultEffort = level
		}
	}
}

// rawCatalogString 职责：读取 JSON 字符串；使用：模型字段解析；边界：缺失或类型错误返回空。
func rawCatalogString(raw json.RawMessage) string {
	var value string
	if len(raw) == 0 || json.Unmarshal(raw, &value) != nil {
		return ""
	}
	return strings.TrimSpace(value)
}

// rawCatalogPositiveInt 职责：读取正整数；使用：模型容量字段解析；边界：缺失或非正数返回零。
func rawCatalogPositiveInt(raw json.RawMessage) int {
	var value int
	if len(raw) == 0 || json.Unmarshal(raw, &value) != nil || value <= 0 {
		return 0
	}
	return value
}

// validEffortLevel 职责：校验公开档位名；使用：过滤目录字段；边界：只接受小写字母开头且长度受限的名称。
func validEffortLevel(value string) bool {
	if value == "" || value == "default" || len(value) > 64 {
		return false
	}
	for index, r := range value {
		if (r >= 'a' && r <= 'z') || (index > 0 && r >= '0' && r <= '9') || (index > 0 && (r == '_' || r == '-')) {
			continue
		}
		return false
	}
	return true
}
