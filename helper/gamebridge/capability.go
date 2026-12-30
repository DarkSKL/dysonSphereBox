package gamebridge

// 文件职责：提取当前插件目录中可由专业角色使用的能力描述。
// 使用：世界观测和角色注册；边界：仅保留名称、种类和参数 Schema，动态 opcode 不跨连接复用。

import "encoding/json"

// Capability 职责：描述游戏工具的当前能力；使用：按技能范围构造模型工具定义；边界：查询与动作预演分别授权。
type Capability struct {
	Name        string          `json:"name"`
	Kind        string          `json:"kind"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// catalogCapabilities 职责：转换动态目录；使用：世界观测完成后；边界：只返回查询和动作描述，不注册订阅或执行工具。
func catalogCapabilities(catalog Catalog) []Capability {
	result := make([]Capability, 0, len(catalog.Services))
	for _, item := range catalog.Services {
		kind, _ := item["kind"].(string)
		if kind != "query" && kind != "action" {
			continue
		}
		name, _ := item["name"].(string)
		description, _ := item["description"].(string)
		raw, err := json.Marshal(item["inputSchema"])
		if err != nil || name == "" {
			continue
		}
		result = append(result, Capability{Name: name, Kind: kind, Description: description, InputSchema: raw})
	}
	return result
}
