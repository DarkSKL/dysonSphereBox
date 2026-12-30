package agent

// 文件职责：实现动态系统提示词 PromptBuilder，按当前用户、会话、高级隐藏配置与执行权限组装最终提示词。
// 使用：会话每轮请求前调用 buildSystemPrompt；边界：隐藏工具完全不参与生成，受限工具只生成简要说明，不返回前端或日志明细。

import (
	"DysonSphereBox/agent/harness"
	boxtools "DysonSphereBox/agent/tools"
	"DysonSphereBox/core"
	"fmt"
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
	available  int
	groupState map[string]toolGroupStatus
}

// toolGroupStatus 描述一个可见工具组的权限与工具计数状态。
// 职责：供分组提示词显示已开启/未开启/部分受限；使用：PromptBuilder 与前端无关；边界：不包含隐藏组。
type toolGroupStatus struct {
	enabled   bool
	available int
	total     int
}

// newPromptBuilder 职责：从同一注册版本计算内置组状态；使用：仅输出组级摘要；边界：动态游戏提示由游戏插件注入，停用和隐藏项不进入提示。
func (s *AgentService) newPromptBuilder(view harness.View) *PromptBuilder {
	b := &PromptBuilder{groupState: map[string]toolGroupStatus{}}
	for _, cap := range view.Capabilities {
		if _, known := boxtools.GroupMetadata(cap.Group); !view.Exposed(cap) || !known {
			continue
		}
		st := b.groupState[cap.Group]
		st.total++
		if view.Enabled[cap.Name] {
			st.available++
			b.available++
		}
		b.groupState[cap.Group] = st
	}
	for group, st := range b.groupState {
		st.enabled = s.groupPermissionEnabled(group)
		b.groupState[group] = st
	}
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
	var lines []string
	for _, group := range boxtools.GroupOrder {
		status, exists := builder.groupState[group]
		if !exists || status.total == 0 {
			continue
		}
		info, ok := boxtools.GroupMetadata(group)
		if !ok {
			continue
		}
		stateText := "已开启"
		if !status.enabled {
			stateText = "未开启"
		} else if status.available == 0 {
			stateText = "全部受限"
		} else if status.available < status.total {
			stateText = "部分受限"
		}
		lines = append(lines, fmt.Sprintf("%s：%s", info.DisplayName, stateText))
	}
	if len(lines) == 0 {
		return "无。"
	}
	return strings.Join(lines, "\n")
}

// availableToolsSection 职责：按固定分组顺序列出可用业务摘要；使用：Build；边界：详细工具定义仅由本轮可用目录提供。
func (builder *PromptBuilder) availableToolsSection() string {
	var lines []string
	for _, group := range boxtools.GroupOrder {
		if builder.groupState[group].available > 0 {
			lines = append(lines, boxtools.GroupRegistry[group].Description)
		}
	}
	if len(lines) == 0 {
		return "无。"
	}
	return strings.Join(lines, "\n")
}

// availableToolPromptsSection 生成首轮可用工具说明提示。
// 使用：Build；边界：首轮不重复展开每个工具的提示词与长 Schema，参数结构以模型工具清单为准，保持系统提示词不超过 800 字。
func (builder *PromptBuilder) availableToolPromptsSection() string {
	if builder.available == 0 {
		return "无。"
	}
	return "以本轮清单为准。"
}

// collaborationSection 生成精简工具依赖、协作与按需加载规则。
// 使用：Build；边界：只给出组级通用协作规则，不列出具体工具名；真实依赖关系仍由元数据与网关强制校验。
func (builder *PromptBuilder) collaborationSection() string {
	return "依赖未授权则停止，独立授权任务继续。"
}

// buildSystemPrompt 职责：基于当前目录构造本轮系统提示；使用：主控对话；边界：按身份和会话隔离缓存。
func (s *AgentService) buildSystemPrompt(userID, sessionID string) (string, error) {
	// 身份配置、会话可见范围或注册表发生变化时重建，不解析用户输入中的模板占位符。
	view, err := s.capabilityView(sessionID)
	if err != nil {
		return "", err
	}
	version := fmt.Sprint(view.Version, "/", len(view.Capabilities), "/", core.ConfigRevision())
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
	content := prefix + s.newPromptBuilder(view).Build()
	s.promptCacheMu.Lock()
	if s.promptCache == nil || len(s.promptCache) >= 64 {
		s.promptCache = make(map[string]cachedSystemPrompt)
	}
	s.promptCache[key] = cachedSystemPrompt{version: version, content: content}
	s.promptCacheMu.Unlock()
	return content, nil
}
