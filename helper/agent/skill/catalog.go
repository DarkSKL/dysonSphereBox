package skill

// 文件职责：维护受信任的版本化游戏智能体技能目录。
// 使用：注册器按角色加载技能包并计算授权交集。
// 边界：目录仅声明候选权限，不能替代 MCP 网关或游戏桥的实时授权。

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
)

// catalogData 职责：内置技能配置；使用：Load；边界：由项目维护，不接受模型生成的模板。
//
//go:embed catalog.json
var catalogData []byte

// Package 职责：描述角色技能与候选范围；使用：注册器生成实例与会话；边界：提示词和授权由后端加载。
type Package struct {
	Role             string   `json:"role"`
	Version          int      `json:"version"`
	Name             string   `json:"name"`
	Prompt           string   `json:"prompt"`
	BoxTools         []string `json:"boxTools"`
	GameCapabilities []string `json:"gameCapabilities"`
	Resources        string   `json:"resources"`
	Success          string   `json:"success"`
	LocalRepair      string   `json:"localRepair"`
	Escalation       string   `json:"escalation"`
	MaxRounds        int      `json:"maxRounds"`
	MaxLocalRepairs  int      `json:"maxLocalRepairs"`
}

// Load 职责：按注册键获取技能包快照；使用：每次任务注册；边界：未知角色拒绝，返回独立切片。
func Load(role string) (Package, error) {
	var catalog []Package
	if err := json.Unmarshal(catalogData, &catalog); err != nil {
		return Package{}, err
	}
	for _, entry := range catalog {
		if entry.Role == role {
			return entry, nil
		}
	}
	return Package{}, fmt.Errorf("未知智能体角色：%s", role)
}

// Scope 职责：保存可用的外层工具与内层游戏能力；使用：按两级名称检查；边界：空范围拒绝所有调用。
type Scope struct {
	BoxTools         []string
	GameCapabilities []string
}

// Intersect 职责：计算技能包、玩家授权、动态目录及本次任务的交集；使用：注册与执行前重新计算；边界：没有显式授权的名称不会进入结果。
func (p Package) Intersect(scopes ...Scope) Scope {
	result := Scope{BoxTools: slices.Clone(p.BoxTools), GameCapabilities: slices.Clone(p.GameCapabilities)}
	if len(scopes) == 0 {
		return Scope{}
	}
	for _, scope := range scopes {
		result.BoxTools = slices.DeleteFunc(result.BoxTools, func(name string) bool { return !slices.Contains(scope.BoxTools, name) })
		result.GameCapabilities = slices.DeleteFunc(result.GameCapabilities, func(name string) bool { return !slices.Contains(scope.GameCapabilities, name) })
	}
	slices.Sort(result.BoxTools)
	slices.Sort(result.GameCapabilities)
	return result
}
