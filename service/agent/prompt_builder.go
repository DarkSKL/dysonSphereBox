package agent

// 文件职责：实现动态系统提示词 PromptBuilder，按当前用户、会话、高级隐藏配置与执行权限组装最终提示词。
// 使用：会话每轮请求前调用 buildSystemPrompt；边界：隐藏工具完全不参与生成，受限工具只生成简要说明，不返回前端或日志明细。

import (
	"DysonSphereBox/core"
	"fmt"
	"sort"
	"strings"

	agentConstant "DysonSphereBox/constant/agent"
)

// cachedSystemPrompt 描述一条按用户、会话与权限版本缓存的系统提示词。
// 职责：缓存已生成文本避免同权限状态重复拼接；使用：AgentService.promptCache；边界：仅缓存第二至九章与权限版本，不保存密钥。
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
	service    *AgentService
	snapshot   visibilitySnapshot
	specs      []toolSpec
	available  []toolSpec
	restricted []toolSpec
	hidden     []toolSpec
	groupState map[string]toolGroupStatus
}

// toolGroupStatus 描述一个可见工具组的权限与工具计数状态。
// 职责：供分组提示词显示已开启/未开启/部分受限；使用：PromptBuilder 与前端无关；边界：不包含隐藏组。
type toolGroupStatus struct {
	enabled   bool
	available int
	total     int
}

// newPromptBuilder 基于当前配置与可见性快照构造构建器。
// 使用：buildSystemPrompt；边界：高级隐藏配置读取失败时返回错误并失败关闭，不生成包含隐藏工具的提示词。
func (s *AgentService) newPromptBuilder() (*PromptBuilder, error) {
	snapshot, err := s.loadVisibilitySnapshot()
	if err != nil {
		return nil, err
	}
	builder := &PromptBuilder{
		service:    s,
		snapshot:   snapshot,
		groupState: make(map[string]toolGroupStatus),
	}
	for _, spec := range s.allToolSpecs() {
		if snapshot.isHidden(spec) {
			builder.hidden = append(builder.hidden, spec)
			continue
		}
		builder.specs = append(builder.specs, spec)
		status := builder.groupState[spec.Group]
		status.total++
		if s.isToolAvailable(spec, snapshot) {
			builder.available = append(builder.available, spec)
			status.available++
		} else {
			builder.restricted = append(builder.restricted, spec)
		}
		builder.groupState[spec.Group] = status
	}
	for group, status := range builder.groupState {
		status.enabled = s.groupPermissionEnabled(group)
		builder.groupState[group] = status
	}
	sort.SliceStable(builder.specs, func(left, right int) bool {
		return toolSpecLess(builder.specs[left], builder.specs[right])
	})
	sort.SliceStable(builder.available, func(left, right int) bool {
		return toolSpecLess(builder.available[left], builder.available[right])
	})
	sort.SliceStable(builder.restricted, func(left, right int) bool {
		return toolSpecLess(builder.restricted[left], builder.restricted[right])
	})
	return builder, nil
}

// toolSpecLess 按固定组顺序与工具名排序，保证提示词稳定可缓存。
// 使用：PromptBuilder 排序；边界：未知分组排在末尾。
func toolSpecLess(left, right toolSpec) bool {
	leftIndex, rightIndex := groupSortIndex(left.Group), groupSortIndex(right.Group)
	if leftIndex != rightIndex {
		return leftIndex < rightIndex
	}
	return left.Name < right.Name
}

// groupSortIndex 返回工具组在稳定顺序中的索引。
// 使用：排序；边界：未知分组返回末尾。
func groupSortIndex(group string) int {
	for index, item := range toolGroupOrder {
		if item == group {
			return index
		}
	}
	return len(toolGroupOrder)
}

// Build 按固定章节顺序填充系统提示词模板。
// 使用：buildSystemPrompt；边界：只替换模板占位符，受限工具不输出使用说明与 Schema，隐藏工具不输出任何内容。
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
	for _, group := range toolGroupOrder {
		status, exists := builder.groupState[group]
		if !exists || status.total == 0 {
			continue
		}
		info, ok := toolGroupMetadata(group)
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

// groupCapabilitySection 按固定分组顺序为有可执行能力的工具组生成“组名：能力说明”清单。
// 使用：可用工具组摘要；边界：只输出工具组与简短能力说明，不列具体工具名、描述、参数、提示词或隐藏分组。
func groupCapabilitySection(states map[string]toolGroupStatus) string {
	labels := map[string]string{"encyclopedia": "图鉴成就数据集", "mod": "模组与框架", "system": "存档日志启动", "multiplayer": "房间与开服", "community": "论坛市场", "blueprint": "量化与蓝图", "seed": "种子星系"}
	var lines []string
	for _, group := range toolGroupOrder {
		if states[group].available > 0 {
			lines = append(lines, labels[group])
		}
	}
	if len(lines) == 0 {
		return "无。"
	}
	return strings.Join(lines, "\n")
}

// availableToolsSection 生成当前有可执行能力的工具组清单。
// 使用：Build；边界：只输出工具组名称与简短能力说明，不逐项列出工具；具体可执行工具定义由本轮模型工具清单提供。
func (builder *PromptBuilder) availableToolsSection() string {
	return groupCapabilitySection(builder.groupState)
}

// availableToolPromptsSection 生成首轮可用工具说明提示。
// 使用：Build；边界：首轮不重复展开每个工具的提示词与长 Schema，参数结构以模型工具清单为准，保持系统提示词不超过 800 字。
func (builder *PromptBuilder) availableToolPromptsSection() string {
	if len(builder.available) == 0 {
		return "无。"
	}
	return "以本轮清单为准。"
}

// collaborationSection 生成精简工具依赖、协作与按需加载规则。
// 使用：Build；边界：只给出组级通用协作规则，不列出具体工具名；真实依赖关系仍由元数据与网关强制校验。
func (builder *PromptBuilder) collaborationSection() string {
	return "依赖未授权则停止，独立授权任务继续。"
}

// permissionSignature 计算当前用户可见提示词依赖的权限与可见性签名。
// 使用：提示词缓存键；边界：包含现有开关、业务组覆盖布尔值与隐藏签名，不包含密钥或文件内容。
func (s *AgentService) permissionSignature() string {
	visibility, err := s.visibilitySignature()
	if err != nil {
		visibility = "invalid"
	}
	groups := make([]string, 0, len(toolGroupOrder))
	for _, group := range toolGroupOrder {
		groups = append(groups, fmt.Sprintf("%s=%t", group, s.groupPermissionEnabled(group)))
	}
	return fmt.Sprintf("p%d|%t%t%t%t|%s|%s",
		s.permissionVersion.Load(),
		s.allowDomain(agentConstant.DomainMod),
		s.allowDomain(agentConstant.DomainBlueprint),
		s.allowDomain(agentConstant.DomainMultiplayer),
		s.allowDomain(agentConstant.DomainCommunity),
		strings.Join(groups, ","),
		visibility,
	)
}

// buildSystemPrompt 返回当前用户与会话应使用的动态系统提示词。
// 使用：runLoop 每轮请求与审计日志；边界：按用户/会话隔离缓存，权限或隐藏配置变化后缓存键变化；错误时失败关闭返回错误。
func (s *AgentService) buildSystemPrompt(userID, sessionID string) (string, error) {
	// 身份独立于权限缓存，每轮只拼接一次，不解析用户输入中的模板占位符。
	identity, err := core.InitConfigUnit("System", agentConstant.IdentityKey).Get()
	if err != nil {
		return "", err
	}
	identity = strings.Join(strings.Fields(identity), " ")
	if identity == "" || len([]rune(identity)) > agentConstant.IdentityLimit {
		identity = agentConstant.DefaultIdentity
	}
	prefix := "# 一、身份与职责\n角色描述「" + strings.NewReplacer("「", "（", "」", "）", "#", "＃").Replace(identity) + "」\n"
	version := s.permissionSignature()
	key := strings.TrimSpace(userID) + "|" + strings.TrimSpace(sessionID)
	s.promptCacheMu.Lock()
	if cached, ok := s.promptCache[key]; ok && cached.version == version {
		s.promptCacheMu.Unlock()
		return prefix + cached.content, nil
	}
	s.promptCacheMu.Unlock()
	builder, err := s.newPromptBuilder()
	if err != nil {
		return "", err
	}
	content := builder.Build()
	s.promptCacheMu.Lock()
	if s.promptCache == nil || len(s.promptCache) >= 64 {
		s.promptCache = make(map[string]cachedSystemPrompt)
	}
	s.promptCache[key] = cachedSystemPrompt{version: version, content: content}
	s.promptCacheMu.Unlock()
	return prefix + content, nil
}
