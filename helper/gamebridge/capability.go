package gamebridge

// 文件职责：从协议目录提取跨连接可核对的能力契约。
// 使用：动态发现和动作复核共用；边界：动态编号只在原连接使用，路由与授权由插件与内核负责。

import (
	"encoding/json"
	"reflect"
	"regexp"
	"strings"
)

// Capability 职责：保留插件发布的能力描述；使用：动态路由与审批契约复核；边界：不含连接编号，缺少扩展字段仍可发现。
type Capability capabilityDescriptor[json.RawMessage]

// CapabilityInfo 职责：提供前端可直接消费的契约；使用：Wails 只读列表；边界：Schema 在 JSON 中是对象，不暴露内部原始字节切片。
type CapabilityInfo capabilityDescriptor[map[string]any]

// capabilityDescriptor 职责：统一内存契约与前端视图的字段定义；使用：分别绑定原始 Schema 和对象 Schema；边界：保持相同的 JSON 字段名。
type capabilityDescriptor[Schema any] struct {
	// invalid 标记畸形元数据，保留能力名称供诊断，禁止参与授权。
	invalid           bool
	Skill             *Skill   `json:"skill,omitempty"`
	Name              string   `json:"name"`                        // 插件能力全名，跨连接重新解析。
	Kind              string   `json:"kind"`                        // 查询、动作或订阅。
	Description       string   `json:"description"`                 // 供模型展示，不参与授权。
	Provider          string   `json:"provider"`                    // 提供方标识，允许多段第三方 ID。
	Major             int      `json:"major"`                       // 能力主版本，旧目录默认 1。
	RequiresSession   bool     `json:"requiresSession"`             // 旧目录默认要求进档。
	Effect            string   `json:"effect,omitempty"`            // 动作副作用，变化后需要重新预演。
	Delivery          string   `json:"delivery,omitempty"`          // 订阅投递方式。
	Domain            string   `json:"domain,omitempty"`            // 可选领域提示。
	Tags              []string `json:"tags,omitempty"`              // 可选分类标签。
	AllowDuringThreat bool     `json:"allowDuringThreat,omitempty"` // 仅可信内置动作的敌情放行声明。
	RiskLevel         string   `json:"riskLevel,omitempty"`         // 只能收紧内置风险策略。
	InputSchema       Schema   `json:"inputSchema"`                 // 本次参数契约。
	OutputSchema      Schema   `json:"outputSchema"`                // 结果契约。
	PreviewSchema     Schema   `json:"previewSchema,omitempty"`     // 动作预演契约。
	SampleSchema      Schema   `json:"sampleSchema,omitempty"`      // 订阅样本契约。
}

// capabilityName 职责：核对 SDK 点分标识；使用：路由前检查；边界：不接受空段、空白和通配符。
var capabilityName = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)

// extensionDomain 职责：校验第三方 SDK 域标识；使用：解析目录时只保留合法原值；边界：不允许点号、前导数字或大写字母。
var extensionDomain = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// validDomain 职责：按提供方选择域契约；使用：旧协议身份归一后调用；边界：无效提示降级到命名空间，不影响发现和授权。
func validDomain(provider, domain string) bool {
	switch provider {
	case "":
		return false
	case "game", "assist", "forbidden":
		switch domain {
		case "world", "mecha", "inventory", "research", "factory", "logistics", "construction", "mining", "dyson", "combat", "space", "blueprint", "system":
			return true
		}
		return false
	default:
		return extensionDomain.MatchString(domain)
	}
}

// ProviderID 职责：还原旧目录的提供方；使用：按首段兼容旧版；边界：显式提供方与全名冲突或冒用保留前缀时返回空。
func (c Capability) ProviderID() string {
	if c.invalid || len(c.Name) > 128 || !capabilityName.MatchString(c.Name) {
		return ""
	}
	root, _, _ := strings.Cut(c.Name, ".")
	id := c.Provider
	if id == "" {
		id = root
	}
	if !strings.HasPrefix(c.Name, id+".") || root == "bridge" {
		return ""
	}
	if (root == "game" || root == "assist" || root == "forbidden") && id != root {
		return ""
	}
	return id
}

// SameContract 职责：复核目录中同名能力；使用：分发后重连或审批前；边界：忽略展示文案，身份、风险、参数及回执契约必须一致。
func (c Capability) SameContract(other Capability) bool {
	c.Description, other.Description = "", ""
	return reflect.DeepEqual(c, other)
}

// capabilityFromDescriptor 职责：解码能力及可选字段；使用：观测与重连共用；边界：旧字段缺省时应用协议默认值，畸形描述仅隔离该项。
func capabilityFromDescriptor(item map[string]any) Capability {
	name, _ := item["name"].(string)
	kind, _ := item["kind"].(string)
	c := Capability{Major: 1, RequiresSession: true}
	base := make(map[string]any, len(item))
	for key, v := range item {
		if !strings.EqualFold(key, "skill") {
			base[key] = v
		}
	}
	raw, err := json.Marshal(base)
	if err != nil || json.Unmarshal(raw, &c) != nil || c.Major < 1 || c.Name != name || c.Kind != kind {
		return Capability{Name: name, Kind: kind, invalid: true}
	}
	if value, present := item["skill"]; present {
		c.Skill = decodeSkill(value)
		c.invalid = c.Skill == nil
	}
	if _, present := item["provider"]; present && c.Provider == "" {
		c.invalid = true
	}
	if len(c.Tags) > 8 {
		c.Tags = c.Tags[:8]
	}
	if len(c.Tags) == 0 {
		c.Tags = nil
	}
	explicit := c.Provider != ""
	provider := c.ProviderID()
	if !explicit {
		c.Provider = provider
	}
	if !validDomain(provider, c.Domain) {
		c.Domain = ""
	}
	c.AllowDuringThreat = c.AllowDuringThreat && explicit && c.Kind == "action" && (provider == "game" || provider == "assist")
	if c.Provider == "forbidden" || strings.HasPrefix(name, "forbidden.") {
		c.RiskLevel = "forbidden"
	}
	return c
}

// catalogCapabilities 职责：投影完整目录；使用：观测完成后交给分发策略；边界：保留订阅和隔离项供诊断。
func catalogCapabilities(catalog Catalog) []Capability {
	result := make([]Capability, 0, len(catalog.Services))
	for _, item := range catalog.Services {
		result = append(result, capabilityFromDescriptor(item))
	}
	return result
}
