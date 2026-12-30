package skill

// 文件职责：验证技能目录角色与插件能力归属。
// 使用：项目测试；边界：读取内置技能包，不连接游戏插件。

import "testing"

// TestCatalog 职责：验证十一类子 Agent 和主规划包可加载；使用：防止遗漏角色与能力；边界：实际授权仍需动态交集。
func TestCatalog(t *testing.T) {
	roles := []string{"gathering", "production", "construction", "storage_flow", "logistics", "research", "power", "navigation", "dyson", "defense", "tool_assistant", "planner"}
	for _, role := range roles {
		p, err := Load(role)
		if err != nil || p.Version < 1 || p.Prompt == "" || len(p.BoxTools) == 0 {
			t.Fatalf("%s: %+v %v", role, p, err)
		}
		if role == "tool_assistant" && len(p.GameCapabilities) > 0 {
			t.Fatal("工具助手包含游戏能力")
		}
	}
	planner, err := Load("planner")
	if err != nil || len(planner.GameCapabilities) != 93 {
		t.Fatalf("插件能力目录数量：%d %v", len(planner.GameCapabilities), err)
	}
	if _, err := Load("unknown"); err == nil {
		t.Fatal("未知角色被接受")
	}
}
