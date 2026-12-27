package settings

// 文件职责：定义 Agent 模型服务按厂商保存的连接档案及 JSON 编解码辅助。
// 使用：service/agent 读写 Agent 配置分组中的多厂商连接配置时调用。
// 边界：只处理内存结构与字符串转换，不读取数据库、不发起网络请求，也不返回前端 DTO。

import (
	"encoding/json"
	"maps"
	"strings"
)

// Profile 描述单个模型服务厂商连接配置。
// 使用：AgentService 保存和恢复当前激活厂商的 Base URL、模型与密钥；边界：APIKey 只保存在后端配置中，不直接返回前端。
type Profile struct {
	// Efforts 按模型保存当前地址的思考等级，未设置时沿用服务默认值。
	Efforts map[string]string `json:"efforts,omitempty"`
	// BaseURL 职责：OpenAI 兼容接口基础地址；使用：拼接 /chat/completions 与 /models；边界：空表示该厂商尚未配置。
	BaseURL string `json:"baseUrl"`
	// Model 职责：当前选择的模型名称；使用：模型请求体 model 字段；边界：空表示尚未选择模型。
	Model string `json:"model"`
	// APIKey 职责：当前厂商的访问密钥；使用：仅后端构造鉴权头；边界：空表示未保存密钥。
	APIKey string `json:"apiKey,omitempty"`
}

// Profiles 描述按厂商标识保存的连接档案映射。
// 使用：AgentService 保存多厂商配置并通过激活厂商标识切换；边界：调用方修改前应自行克隆，避免共享 map 被并发读写。
type Profiles map[string]Profile

// Parse 将配置中的 JSON 文本解析为厂商档案映射。
// 使用：AgentService 读取多厂商连接配置；边界：空值或非法 JSON 返回空映射，不抛出错误，避免损坏的旧配置阻止应用启动。
func Parse(raw string) Profiles {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Profiles{}
	}
	var profiles Profiles
	if err := json.Unmarshal([]byte(trimmed), &profiles); err != nil || profiles == nil {
		return Profiles{}
	}
	return profiles
}

// Encode 将厂商档案映射序列化为配置字符串。
// 使用：AgentService 保存多厂商连接配置；边界：只序列化内存结构，编码失败时返回错误由服务层回滚或提示。
func Encode(profiles Profiles) (string, error) {
	if profiles == nil {
		profiles = Profiles{}
	}
	encoded, err := json.Marshal(profiles)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

// Clone 复制一份厂商档案映射。
// 使用：AgentService 在写入前保留旧配置快照；边界：值为结构体副本，不复制其他外部状态。
func Clone(profiles Profiles) Profiles {
	result := make(Profiles, len(profiles))
	for provider, profile := range profiles {
		profile.Efforts = maps.Clone(profile.Efforts)
		result[provider] = profile
	}
	return result
}

// SameBaseURL 判断两个服务地址在忽略空白与末尾斜杠后是否相同。
// 使用：AgentService 在密钥留空时判断能否复用已保存密钥；边界：仅做文本比较，不解析域名或验证连通性。
func SameBaseURL(left, right string) bool {
	return strings.EqualFold(strings.TrimRight(strings.TrimSpace(left), "/"), strings.TrimRight(strings.TrimSpace(right), "/"))
}
