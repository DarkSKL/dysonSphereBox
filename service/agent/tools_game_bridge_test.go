package agent

import (
	"testing"

	agentConstant "DysonSphereBox/constant/agent"
)

// TestGameToolPermissions 验证游戏组与写入权限独立于其他业务分组。
func TestGameToolPermissions(t *testing.T) {
	service, _ := newPermissionTestService(t, "")
	check := func(query, execute bool) {
		t.Helper()
		tools, err := service.ListTools()
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, tool := range tools {
			if tool.Group != "game" {
				continue
			}
			count++
			want := query
			if tool.Name == "execute_game_action" {
				want = execute
			}
			if tool.GroupName != "游戏操作" || tool.Enabled != want {
				t.Fatalf("工具分组或权限异常：%+v", tool)
			}
		}
		if count != 5 {
			t.Fatalf("游戏工具数量异常：%d", count)
		}
	}
	check(true, false)
	setTestAgentConfig(t, agentConstant.ConfigKeyAllowModWrite, "true")
	check(true, false)
	setTestAgentConfig(t, agentConstant.ConfigKeyAllowGameWrite, "true")
	check(true, true)
	setTestAgentConfig(t, agentConstant.ConfigKeyAllowGroupGame, "false")
	check(false, false)
}
