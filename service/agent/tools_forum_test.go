package agent

// 文件职责：验证论坛只读与回复写入工具的参数校验、社区权限开关与依赖保护，不发起真实网络请求。
// 使用：go test ./service/agent；覆盖 5 个论坛工具及社区权限域过滤的本地拒绝分支。
// 边界：不验证远端论坛响应与账号会话，需要真实服务端的场景由运行期手工验证。

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/core"
	systemModel "DysonSphereBox/model/system"
	"DysonSphereBox/service/forum"
)

// setupAgentConfigDB 创建仅含 system_configs 的临时 SQLite 并接管全局数据库引用。
// 使用：需要验证 AllowCommunity 开关影响的测试；边界：仅测试期间生效，结束后恢复原引用。
func setupAgentConfigDB(t *testing.T, allowCommunity bool) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "agent-test.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&systemModel.Config{}); err != nil {
		t.Fatal(err)
	}
	value := "false"
	if allowCommunity {
		value = "true"
	}
	if err := db.Create(&systemModel.Config{
		Group: agentConstant.ConfigGroup,
		Key:   agentConstant.ConfigKeyAllowCommunity,
		Value: value,
	}).Error; err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	previous := core.GLOBAL.DB
	core.GLOBAL.DB = db
	t.Cleanup(func() {
		core.GLOBAL.DB = previous
		_ = sqlDB.Close()
	})
}

// TestForumToolParameterValidation 校验论坛只读工具在联网前拒绝非法参数。
// 使用：工具回归测试；边界：注入空论坛服务实例以停留在参数校验阶段，不访问网络。
func TestForumToolParameterValidation(t *testing.T) {
	service := &AgentService{Deps: Dependencies{Forum: &forum.ForumService{}}}
	cases := []struct {
		name    string
		call    func(context.Context, json.RawMessage) (any, error)
		args    string
		wantErr string
	}{
		{
			name:    "keyword too long",
			call:    service.toolListForumPosts,
			args:    `{"keyword":"` + strings.Repeat("a", 121) + `"}`,
			wantErr: "keyword 不能超过 120 个字符",
		},
		{
			name:    "invalid sort",
			call:    service.toolListForumPosts,
			args:    `{"sort":"unknown"}`,
			wantErr: "sort 必须为 latest、hot 或 replies",
		},
		{
			name:    "invalid pageSize",
			call:    service.toolListForumPosts,
			args:    `{"pageSize":21}`,
			wantErr: "pageSize 必须在 1 到 20 之间",
		},
		{
			name:    "unknown field",
			call:    service.toolListForumPosts,
			args:    `{"sessionKey":"x"}`,
			wantErr: "工具参数格式不正确",
		},
		{
			name:    "missing postId for detail",
			call:    service.toolGetForumPost,
			args:    `{}`,
			wantErr: "postId 必须为正整数",
		},
		{
			name:    "missing postId for replies",
			call:    service.toolListForumReplies,
			args:    `{}`,
			wantErr: "postId 必须为正整数",
		},
		{
			name:    "invalid reply pageSize",
			call:    service.toolListForumReplies,
			args:    `{"postId":1,"pageSize":21}`,
			wantErr: "pageSize 必须在 1 到 20 之间",
		},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			_, err := item.call(context.Background(), json.RawMessage(item.args))
			if err == nil || !strings.Contains(err.Error(), item.wantErr) {
				t.Fatalf("expected error containing %q, got %v", item.wantErr, err)
			}
		})
	}
}

// TestForumReplyToolParameterValidation 校验回复写入工具在联网前拒绝非法或越权参数。
// 使用：工具回归测试；边界：开启社区开关并注入空论坛服务，仅覆盖本地校验分支。
func TestForumReplyToolParameterValidation(t *testing.T) {
	setupAgentConfigDB(t, true)
	service := &AgentService{Deps: Dependencies{Forum: &forum.ForumService{}}}
	cases := []struct {
		name    string
		call    func(context.Context, json.RawMessage) (any, error)
		args    string
		wantErr string
	}{
		{
			name:    "post reply missing postId",
			call:    service.toolReplyForumPost,
			args:    `{"body":"hello"}`,
			wantErr: "postId 必须为正整数",
		},
		{
			name:    "post reply negative postId",
			call:    service.toolReplyForumPost,
			args:    `{"postId":-1,"body":"hello"}`,
			wantErr: "工具参数格式不正确",
		},
		{
			name:    "post reply blank body",
			call:    service.toolReplyForumPost,
			args:    `{"postId":1,"body":"   "}`,
			wantErr: "回复正文不能为空",
		},
		{
			name:    "post reply body too long",
			call:    service.toolReplyForumPost,
			args:    `{"postId":1,"body":"` + strings.Repeat("a", 20001) + `"}`,
			wantErr: "回复正文不能超过 20000 个字符",
		},
		{
			name:    "post reply invalid bodyFormat",
			call:    service.toolReplyForumPost,
			args:    `{"postId":1,"body":"hello","bodyFormat":"html"}`,
			wantErr: "bodyFormat 必须为 markdown 或 plain",
		},
		{
			name:    "post reply rejects sessionKey",
			call:    service.toolReplyForumPost,
			args:    `{"postId":1,"body":"hello","sessionKey":"x"}`,
			wantErr: "工具参数格式不正确",
		},
		{
			name:    "post reply rejects file path",
			call:    service.toolReplyForumPost,
			args:    `{"postId":1,"body":"hello","filePath":"C:\\temp\\a.png"}`,
			wantErr: "工具参数格式不正确",
		},
		{
			name:    "comment reply rejects images",
			call:    service.toolReplyForumComment,
			args:    `{"postId":1,"replyToReplyId":2,"body":"hello","images":[]}`,
			wantErr: "工具参数格式不正确",
		},
		{
			name:    "comment reply missing replyToReplyId",
			call:    service.toolReplyForumComment,
			args:    `{"postId":1,"body":"hello"}`,
			wantErr: "replyToReplyId 必须为正整数",
		},
		{
			name:    "comment reply blank body",
			call:    service.toolReplyForumComment,
			args:    `{"postId":1,"replyToReplyId":2,"body":""}`,
			wantErr: "回复正文不能为空",
		},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			_, err := item.call(context.Background(), json.RawMessage(item.args))
			if err == nil || !strings.Contains(err.Error(), item.wantErr) {
				t.Fatalf("expected error containing %q, got %v", item.wantErr, err)
			}
		})
	}
}

// TestForumReplyToolsRequireCommunity 校验社区开关关闭时回复工具在 Handler 侧拒绝执行。
// 使用：工具回归测试；边界：数据库未初始化时配置读取回退为关闭，不触发论坛服务。
func TestForumReplyToolsRequireCommunity(t *testing.T) {
	service := &AgentService{Deps: Dependencies{Forum: &forum.ForumService{}}}
	calls := []struct {
		name string
		call func(context.Context, json.RawMessage) (any, error)
		args string
	}{
		{name: "post reply", call: service.toolReplyForumPost, args: `{"postId":1,"body":"hello"}`},
		{name: "comment reply", call: service.toolReplyForumComment, args: `{"postId":1,"replyToReplyId":2,"body":"hello"}`},
	}
	for _, item := range calls {
		t.Run(item.name, func(t *testing.T) {
			_, err := item.call(context.Background(), json.RawMessage(item.args))
			if err == nil || err.Error() != "社区工具未启用" {
				t.Fatalf("expected community disabled error, got %v", err)
			}
		})
	}
}

// TestForumToolsRequireDependency 校验论坛服务未注入时返回明确中文错误。
// 使用：工具回归测试；边界：只覆盖依赖缺失分支，不触发论坛请求。
func TestForumToolsRequireDependency(t *testing.T) {
	service := &AgentService{}
	calls := []struct {
		name string
		call func(context.Context, json.RawMessage) (any, error)
		args string
	}{
		{name: "list", call: service.toolListForumPosts, args: `{}`},
		{name: "detail", call: service.toolGetForumPost, args: `{"postId":1}`},
		{name: "replies", call: service.toolListForumReplies, args: `{"postId":1}`},
	}
	for _, item := range calls {
		t.Run(item.name, func(t *testing.T) {
			_, err := item.call(context.Background(), json.RawMessage(item.args))
			if err == nil || err.Error() != "论坛服务不可用" {
				t.Fatalf("expected dependency error, got %v", err)
			}
		})
	}

	t.Run("reply tools dependency", func(t *testing.T) {
		setupAgentConfigDB(t, true)
		replyService := &AgentService{}
		replyCalls := []struct {
			name string
			call func(context.Context, json.RawMessage) (any, error)
			args string
		}{
			{name: "post reply", call: replyService.toolReplyForumPost, args: `{"postId":1,"body":"hello"}`},
			{name: "comment reply", call: replyService.toolReplyForumComment, args: `{"postId":1,"replyToReplyId":2,"body":"hello"}`},
		}
		for _, item := range replyCalls {
			_, err := item.call(context.Background(), json.RawMessage(item.args))
			if err == nil || err.Error() != "论坛服务不可用" {
				t.Fatalf("%s: expected dependency error, got %v", item.name, err)
			}
		}
	})
}

// TestCommunityDomainControlsForumTools 校验社区开关统一控制论坛只读查询与回复写入工具。
// 使用：工具注册过滤与 ListTools 回归；边界：临时 SQLite 仅保存 AllowCommunity 配置。
func TestCommunityDomainControlsForumTools(t *testing.T) {
	forumToolNames := []string{
		"list_forum_posts",
		"get_forum_post",
		"list_forum_replies",
		"reply_forum_post",
		"reply_forum_comment",
	}
	hasTool := func(specs []toolSpec, name string) bool {
		for _, spec := range specs {
			if spec.Name == name {
				return true
			}
		}
		return false
	}
	findTool := func(tools []ToolInfoDTO, name string) *ToolInfoDTO {
		for index := range tools {
			if tools[index].Name == name {
				return &tools[index]
			}
		}
		return nil
	}

	t.Run("disabled by default", func(t *testing.T) {
		service := &AgentService{}
		specs := service.enabledToolSpecs()
		if !hasTool(specs, "get_app_status") {
			t.Fatal("read-only domain tools should remain enabled")
		}
		for _, spec := range specs {
			if spec.Domain == agentConstant.DomainCommunity {
				t.Fatalf("community tool should not be registered while disabled: %s", spec.Name)
			}
		}
		tools, err := service.ListTools()
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range forumToolNames {
			item := findTool(tools, name)
			if item == nil {
				t.Fatalf("expected tool %s in list", name)
			}
			if item.Domain != agentConstant.DomainCommunity || item.Enabled {
				t.Fatalf("tool %s should be community domain and disabled, got %+v", name, *item)
			}
		}
	})

	t.Run("enabled then disabled", func(t *testing.T) {
		setupAgentConfigDB(t, true)
		service := &AgentService{}
		specs := service.enabledToolSpecs()
		for _, name := range forumToolNames {
			if !hasTool(specs, name) {
				t.Fatalf("community tool should be registered while enabled: %s", name)
			}
		}
		tools, err := service.ListTools()
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range forumToolNames {
			item := findTool(tools, name)
			if item == nil || !item.Enabled {
				t.Fatalf("tool %s should be enabled while community enabled: %+v", name, item)
			}
		}
		unit := core.InitConfigUnit(agentConstant.ConfigGroup, agentConstant.ConfigKeyAllowCommunity)
		if err := unit.Set("false"); err != nil {
			t.Fatal(err)
		}
		specs = service.enabledToolSpecs()
		for _, name := range forumToolNames {
			if hasTool(specs, name) {
				t.Fatalf("community tool should stop being registered after disabling: %s", name)
			}
		}
	})
}
