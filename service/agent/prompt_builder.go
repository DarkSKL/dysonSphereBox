package agent

// 文件职责：实现动态系统提示词 PromptBuilder，按当前用户、会话、高级隐藏配置与执行权限组装最终提示词。
// 使用：会话每轮请求前调用 buildSystemPrompt；边界：隐藏工具完全不参与生成，受限工具只生成简要说明，不返回前端或日志明细。

import (
	"DysonSphereBox/agent/harness"
	boxtools "DysonSphereBox/agent/tools"
	"DysonSphereBox/core"
	"fmt"
	"sort"
	"strings"

	agentConstant "DysonSphereBox/agent/constant"
)

// cachedSystemPrompt 描述一条按用户、会话与权限版本缓存的系统提示词。
// 职责：缓存已生成文本避免同权限状态重复拼接；使用：AgentService.promptCache；边界：绑定身份配置和权限版本，不保存密钥。
type cachedSystemPrompt struct {
	version string
	content string
}

// clearPromptCache 清空系统提示词缓存。
// 使用：权限设置保存后立即调用；边界：不修改会话历史或其他缓存。
func (s *AgentService) clearPromptCache() {
	s.promptCacheMu.Lock()
	s.promptCache = nil
	s.promptCacheMu.Unlock()
}

// PromptBuilder 负责根据当前可见性与执行权限生成系统提示词片段。
// 职责：分类可用/受限工具、生成组状态、工具使用说明、受限摘要与依赖协作规则；使用：AgentService.buildSystemPrompt；边界：不发送隐藏工具、不发送受限工具参数结构，不直接调用工具。
type PromptBuilder struct {
	groups []string
	direct []string
}

// newPromptBuilder 只采用本会话视图可执行项。未知业务组与本地工具按同一授权快照投影。
func (*AgentService) newPromptBuilder(view harness.View) *PromptBuilder {
	b := &PromptBuilder{}
	groups := map[string]bool{}
	for _, c := range view.Capabilities {
		if !view.Enabled[c.Name] || c.Hidden || !view.Exposed(c) {
			continue
		}
		if c.ToolName == "read_game_skill" {
			b.direct = append(b.direct, c.ToolName)
			continue
		}
		if c.Group != "" {
			groups[c.Group] = true
		}
	}
	for name := range groups {
		b.groups = append(b.groups, name)
	}
	sort.Strings(b.groups)
	return b
}

// Build 职责：替换组级提示；使用：缓存主控公共内容；边界：不缓存实时进档信息。
func (builder *PromptBuilder) Build() string {
	output := agentConstant.SystemPromptTemplate
	replacements := map[string]string{
		agentConstant.PromptPlaceholderToolGroupPermissions: builder.groupPermissionsSection(),
		agentConstant.PromptPlaceholderAvailableTools:       builder.availableToolsSection(),
		agentConstant.PromptPlaceholderAvailableToolPrompts: builder.availableToolPromptsSection(),
		agentConstant.PromptPlaceholderToolCollaboration:    builder.collaborationSection(),
	}
	for placeholder, value := range replacements {
		output = strings.ReplaceAll(output, placeholder, value)
	}
	return strings.TrimSpace(output)
}

// groupPermissionsSection 生成精简工具组权限状态。
// 使用：Build；边界：只输出至少包含一个非隐藏工具的组与简短状态，不发送完整组公共提示词，不引用隐藏工具。
func (builder *PromptBuilder) groupPermissionsSection() string {
	if len(builder.groups) == 0 {
		return "本轮没有可加载的分组。"
	}
	return "已授权组：" + strings.Join(builder.groups, ",")
}

func (builder *PromptBuilder) availableToolsSection() string {
	var lines []string
	for _, g := range builder.groups {
		if meta, ok := boxtools.GroupMetadata(g); ok {
			lines = append(lines, meta.Description)
		}
	}
	if len(lines) == 0 {
		return "按上列组名选组，加载后可见单项工具。"
	}
	return strings.Join(lines, "\n")
}

func (builder *PromptBuilder) availableToolPromptsSection() string {
	if len(builder.direct) > 0 {
		return "可直接查阅：" + strings.Join(builder.direct, ",")
	}
	return "参数以本轮清单为准。"
}

func (builder *PromptBuilder) collaborationSection() string {
	return "依赖被拒时停止，独立授权任务继续。"
}

// buildSystemPrompt 职责：基于当前目录构造本轮系统提示；使用：主控对话；边界：按身份和会话隔离缓存。
func (s *AgentService) buildSystemPrompt(userID, sessionID string) (string, error) {
	// 身份配置、会话可见范围或注册表发生变化时重建，不解析用户输入中的模板占位符。
	view, err := s.capabilityView(sessionID)
	if err != nil {
		return "", err
	}
	return s.promptFor(userID, sessionID, view)
}

// promptFor 与分组懒加载共用同一会话快照，实时位置只通过 beforeTurn 补充。
func (s *AgentService) promptFor(userID, sessionID string, view harness.View) (string, error) {
	builder := s.newPromptBuilder(view)
	version := fmt.Sprint(view.Version, "/", builder.groups, "/", builder.direct, "/", core.ConfigRevision())
	key := strings.TrimSpace(userID) + "|" + strings.TrimSpace(sessionID)
	s.promptCacheMu.Lock()
	if cached, ok := s.promptCache[key]; ok && cached.version == version {
		s.promptCacheMu.Unlock()
		return cached.content, nil
	}
	s.promptCacheMu.Unlock()
	identity, err := core.InitConfigUnit("System", agentConstant.IdentityKey).Get()
	if err != nil {
		return "", err
	}
	identity = strings.Join(strings.Fields(identity), " ")
	if identity == "" || len([]rune(identity)) > agentConstant.IdentityLimit {
		identity = agentConstant.DefaultIdentity
	}
	prefix := "# 一、身份与职责\n角色描述「" + strings.NewReplacer("「", "（", "」", "）", "#", "＃").Replace(identity) + "」\n"
	content := prefix + builder.Build()
	s.promptCacheMu.Lock()
	if s.promptCache == nil || len(s.promptCache) >= 64 {
		s.promptCache = make(map[string]cachedSystemPrompt)
	}
	s.promptCache[key] = cachedSystemPrompt{version: version, content: content}
	s.promptCacheMu.Unlock()
	return content, nil
}
