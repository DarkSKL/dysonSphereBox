package agent

// 文件职责：验证资源市场查询工具的参数校验、登录态拒绝、社区权限开关与依赖保护，不发起真实网络请求。
// 使用：go test ./service/agent；覆盖 search_market_resources 的本地拒绝分支与社区域过滤。
// 边界：不验证远端市场响应与真实账号登录，需要服务端的场景由运行期手工验证。

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/core"
	"DysonSphereBox/service/market"
)

// TestMarketToolParameterValidation 校验资源市场查询工具在联网前拒绝非法参数。
// 使用：工具回归测试；边界：注入空市场服务实例以停留在参数校验阶段，不访问网络。
func TestMarketToolParameterValidation(t *testing.T) {
	service := &AgentService{Deps: Dependencies{Market: &market.MarketService{}}}
	cases := []struct {
		name    string
		args    string
		wantErr string
	}{
		{
			name:    "keyword too long",
			args:    `{"keyword":"` + strings.Repeat("a", 81) + `"}`,
			wantErr: "keyword 不能超过 80 个字符",
		},
		{
			name:    "invalid sort",
			args:    `{"sort":"unknown"}`,
			wantErr: "sort 必须为 latest、likes、downloads 或 rating",
		},
		{
			name:    "invalid resource type",
			args:    `{"resourceType":"mod,cover"}`,
			wantErr: "resourceType 必须为 mod、blueprint、save、mecha 或 shell",
		},
		{
			name:    "invalid page",
			args:    `{"page":-1}`,
			wantErr: "page 必须大于 0",
		},
		{
			name:    "invalid pageSize",
			args:    `{"pageSize":101}`,
			wantErr: "pageSize 必须在 1 到 100 之间",
		},
		{
			name:    "unknown field",
			args:    `{"sessionKey":"x"}`,
			wantErr: "工具参数格式不正确",
		},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			_, err := service.toolSearchMarketResources(context.Background(), json.RawMessage(item.args))
			if err == nil || !strings.Contains(err.Error(), item.wantErr) {
				t.Fatalf("expected error containing %q, got %v", item.wantErr, err)
			}
		})
	}
}

// TestMarketToolRequiresLogin 校验未登录时资源市场查询工具拒绝执行。
// 使用：工具回归测试；边界：不初始化账号会话，业务服务在发起网络请求前返回未登录错误。
func TestMarketToolRequiresLogin(t *testing.T) {
	service := &AgentService{Deps: Dependencies{Market: &market.MarketService{}}}
	_, err := service.toolSearchMarketResources(context.Background(), json.RawMessage(`{"keyword":"蓝图"}`))
	if err == nil || !strings.Contains(err.Error(), "请先登录账号") {
		t.Fatalf("expected unauthorized error, got %v", err)
	}
}

// TestMarketToolRequiresDependency 校验资源市场服务未注入时返回明确中文错误。
// 使用：工具回归测试；边界：只覆盖依赖缺失分支，不触发市场请求。
func TestMarketToolRequiresDependency(t *testing.T) {
	service := &AgentService{}
	_, err := service.toolSearchMarketResources(context.Background(), json.RawMessage(`{}`))
	if err == nil || err.Error() != "资源市场服务不可用" {
		t.Fatalf("expected dependency error, got %v", err)
	}
}

// TestCommunityDomainControlsMarketTool 校验社区开关控制资源市场查询工具的注册与启用状态。
// 使用：工具注册过滤与 ListTools 回归；边界：临时 SQLite 仅保存 AllowCommunity 配置。
func TestCommunityDomainControlsMarketTool(t *testing.T) {
	const toolName = "search_market_resources"
	hasTool := func(specs []toolSpec, name string) bool {
		for _, spec := range specs {
			if spec.Name == name {
				return true
			}
		}
		return false
	}
	service := &AgentService{}
	if hasTool(service.enabledToolSpecs(), toolName) {
		t.Fatalf("community tool should not be registered while disabled: %s", toolName)
	}
	tools, err := service.ListTools()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range tools {
		if item.Name != toolName {
			continue
		}
		found = true
		if item.Domain != agentConstant.DomainCommunity || item.Enabled {
			t.Fatalf("tool %s should be community domain and disabled, got %+v", toolName, item)
		}
	}
	if !found {
		t.Fatalf("expected tool %s in list", toolName)
	}

	setupAgentConfigDB(t, true)
	if !hasTool(service.enabledToolSpecs(), toolName) {
		t.Fatalf("community tool should be registered while enabled: %s", toolName)
	}
	tools, err = service.ListTools()
	if err != nil {
		t.Fatal(err)
	}
	found = false
	for _, item := range tools {
		if item.Name == toolName {
			found = true
			if !item.Enabled || item.Domain != agentConstant.DomainCommunity {
				t.Fatalf("tool %s should be enabled while community enabled, got %+v", toolName, item)
			}
		}
	}
	if !found {
		t.Fatalf("expected tool %s in list while enabled", toolName)
	}
	unit := core.InitConfigUnit(agentConstant.ConfigGroup, agentConstant.ConfigKeyAllowCommunity)
	if err := unit.Set("false"); err != nil {
		t.Fatal(err)
	}
	if hasTool(service.enabledToolSpecs(), toolName) {
		t.Fatalf("community tool should stop being registered after disabling: %s", toolName)
	}
}
