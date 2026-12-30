package agent

// 文件职责：解析主控配置与状态。使用：状态面板和模型运行快照。边界：不装配第二套模型或权限。

import (
	agentConstant "DysonSphereBox/agent/constant"
	"DysonSphereBox/agent/llm"
	agentSettings "DysonSphereBox/agent/settings"
	"DysonSphereBox/core"
	"DysonSphereBox/helper/system/account"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// configUnit 创建 Agent 分组配置访问器。
// 使用：配置读写方法内部调用；边界：不缓存访问器，不访问数据库直到 Get/Set。
func (s *AgentService) configUnit(key string) *core.ConfigUnit {
	return core.InitConfigUnit(agentConstant.ConfigGroup, key)
}

// readConfig 读取配置值，数据库未就绪时返回空字符串。
// 使用：状态与设置读取；边界：吞掉未初始化错误用于展示，写入路径必须显式处理错误。
func (s *AgentService) readConfig(key string) string {
	value, err := s.configUnit(key).Get()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(value)
}

// readBoolConfig 读取布尔配置。
// 使用：权限开关读取；边界：仅 "true" 视为开启，其余为关闭。
func (s *AgentService) readBoolConfig(key string) bool {
	return strings.EqualFold(s.readConfig(key), "true")
}

// readBoolConfigDefault 读取布尔配置并支持缺省值。
// 使用：Tasks 扩展与自动恢复默认开启配置；边界：读取失败或空值返回 defaultValue。
func (s *AgentService) readBoolConfigDefault(key string, defaultValue bool) bool {
	value, err := s.configUnit(key).Get()
	if err != nil || strings.TrimSpace(value) == "" {
		return defaultValue
	}
	return strings.EqualFold(strings.TrimSpace(value), "true")
}

// autoResumeSettings 读取自动恢复开关与每轮用户消息恢复上限。
// 使用：终态通知与自动恢复调度；边界：默认启用、默认上限 2，非法值回退并钳制到最大值。
func (s *AgentService) autoResumeSettings() (bool, int) {
	enabled := s.readBoolConfigDefault(agentConstant.ConfigKeyAutoResumeEnabled, true)
	limit := agentConstant.AutoResumeDefaultLimit
	if raw := s.readConfig(agentConstant.ConfigKeyAutoResumeLimit); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	if limit > agentConstant.AutoResumeMaxLimit {
		limit = agentConstant.AutoResumeMaxLimit
	}
	if limit < 1 {
		limit = 1
	}
	return enabled, limit
}

// llmConfig 根据当前配置构造 LLM 配置。
// 使用：SendMessage 校验与 runLoop 创建客户端；边界：不记录 API Key。
func (s *AgentService) llmConfig() llm.Config {
	cfg := llm.Config{
		BaseURL: s.readConfig(agentConstant.ConfigKeyBaseURL),
		Model:   s.readConfig(agentConstant.ConfigKeyModel),
		APIKey:  s.readConfig(agentConstant.ConfigKeyAPIKey),
	}
	provider := s.activeProvider()
	if provider == agentConstant.AccountProvider {
		return s.accountLLMConfig(account.AccountAIBaseURL())
	}
	if provider == agentConstant.DSHProvider {
		return s.dshLLMConfig()
	}
	return s.withProfile(provider, s.providerProfiles()[provider], cfg)
}

// withProfile 职责：复用厂商思考档位和超时；使用：前台与独立规划槽；边界：只有地址一致才读取协议设置。
func (s *AgentService) withProfile(provider string, profile agentSettings.Profile, cfg llm.Config) llm.Config {
	if agentSettings.SameBaseURL(profile.BaseURL, cfg.BaseURL) {
		cfg.Effort = profile.Efforts[cfg.Model]
		if profile.Preset == "deepseek" || (profile.Preset == "" && provider == "deepseek") {
			cfg.ThinkingProtocol = llm.ThinkingDeepSeek
			cfg.ReasoningProfile = llm.ReasoningProfileDeepSeek
		}
		cfg.TimeoutSeconds = profile.Timeout
		for _, item := range profile.Models {
			if item.ID == cfg.Model {
				cfg.Effort = item.Levels[cfg.Effort]
				break
			}
		}
	}
	return cfg
}

// configured 判断模型连接是否已配置。
// 使用：状态展示与发送校验；边界：仅要求 BaseURL 与 Model 非空。
func (s *AgentService) configured() bool {
	cfg := s.llmConfig()
	return strings.TrimSpace(cfg.BaseURL) != "" && strings.TrimSpace(cfg.Model) != ""
}

// allowDomain 判断指定权限域是否已开启（工具自身执行权限）。
// 使用：统一权限网关、Handler 二次校验与权限状态展示；边界：read 域始终允许，community/mod/blueprint/multiplayer 按配置开关决定，缺失或非法值默认拒绝。
func (s *AgentService) allowDomain(domain string) bool {
	switch domain {
	case agentConstant.DomainRead:
		return true
	case agentConstant.DomainCommunity:
		return s.readBoolConfig(agentConstant.ConfigKeyAllowCommunity)
	case agentConstant.DomainMod:
		return s.readBoolConfig(agentConstant.ConfigKeyAllowModWrite)
	case agentConstant.DomainBlueprint:
		return s.readBoolConfig(agentConstant.ConfigKeyAllowBlueprintWrite)
	case agentConstant.DomainMultiplayer:
		return s.readBoolConfig(agentConstant.ConfigKeyAllowMultiplayerWrite)
	default:
		return false
	}
}

// nextID 生成带前缀的进程内唯一标识。
// 使用：会话、消息、任务创建；边界：不保证跨进程唯一。
func (s *AgentService) nextID(prefix string) string {
	return fmt.Sprintf("%s_%d_%d", prefix, time.Now().UnixMilli(), s.idSeq.Add(1))
}

// GetStatus 返回 AI 助手总体状态。
// 使用：前端聊天页初始化与刷新；边界：数据库未就绪或服务未配置时返回可展示的降级状态。
func (s *AgentService) GetStatus() StatusDTO {
	cfg := s.llmConfig()
	settings := s.settingsFromConfig(cfg)
	s.mu.Lock()
	if err := s.ensureSessionsLoadedLocked(); err != nil && s.lastError == "" {
		s.lastError = err.Error()
	}
	sessionCount := len(s.sessions)
	runningID := s.runningID
	lastError, w := s.lastError, s.writer
	s.mu.Unlock()
	if w != nil {
		if err := w.Err(); err != nil {
			lastError = err.Error()
		}
	}
	return StatusDTO{
		Version:               core.Version,
		Configured:            strings.TrimSpace(cfg.BaseURL) != "" && strings.TrimSpace(cfg.Model) != "",
		Model:                 cfg.Model,
		Provider:              settings.Provider,
		BaseURL:               cfg.BaseURL,
		AllowModWrite:         settings.AllowModWrite,
		GamePermissionStage:   settings.GamePermissionStage,
		AllowBlueprintWrite:   settings.AllowBlueprintWrite,
		AllowMultiplayerWrite: settings.AllowMultiplayerWrite,
		AllowCommunity:        settings.AllowCommunity,
		SessionCount:          sessionCount,
		RunningSessionID:      runningID,
		ToolCount:             len(s.currentToolDefs()),
		LastError:             lastError,
	}
}

// settingsFromConfig 将配置转换为脱敏设置 DTO。
// 使用：GetStatus/GetSettings/SaveSettings；边界：不读取或返回密钥明文，仅返回是否存在。
func (s *AgentService) settingsFromConfig(cfg llm.Config) SettingsDTO {
	provider := s.activeProvider()
	return SettingsDTO{
		Provider:              provider,
		BaseURL:               cfg.BaseURL,
		Model:                 cfg.Model,
		AccountEffort:         s.accountSelection(account.AccountAIBaseURL()).Effort,
		HasAPIKey:             strings.TrimSpace(cfg.APIKey) != "",
		Profiles:              s.profilesDTO(s.providerProfiles(), provider, cfg),
		AllowModWrite:         s.readBoolConfig(agentConstant.ConfigKeyAllowModWrite),
		GamePermissionStage:   string(s.gameStage()),
		AllowBlueprintWrite:   s.readBoolConfig(agentConstant.ConfigKeyAllowBlueprintWrite),
		AllowMultiplayerWrite: s.readBoolConfig(agentConstant.ConfigKeyAllowMultiplayerWrite),
		AllowCommunity:        s.readBoolConfig(agentConstant.ConfigKeyAllowCommunity),
	}
}

// GetSettings 返回当前连接与权限设置。
// 使用：前端设置面板打开时调用；边界：只返回 HasAPIKey，不返回密钥。
func (s *AgentService) GetSettings() (SettingsDTO, error) {
	if core.GLOBAL.DB == nil {
		return SettingsDTO{}, errors.New("数据库尚未就绪")
	}
	return s.settingsFromConfig(s.llmConfig()), nil
}

// groupPermissionEnabled 判断业务组是否拥有执行权限。
// 使用：统一权限网关与提示词分组状态；边界：社区组沿用现有 AllowCommunity 开关；其他业务组由开发/服务端配置覆盖，未配置默认开启，异常值默认拒绝。
func (s *AgentService) groupPermissionEnabled(group string) bool {
	if strings.HasPrefix(group, "game_") {
		group = "game"
	}
	if group == "community" {
		return s.readBoolConfig(agentConstant.ConfigKeyAllowCommunity)
	}
	key := ""
	switch group {
	case "game":
		key = agentConstant.ConfigKeyAllowGroupGame
	case "mod":
		key = agentConstant.ConfigKeyAllowGroupMod
	case "blueprint":
		key = agentConstant.ConfigKeyAllowGroupBlueprint
	case "multiplayer":
		key = agentConstant.ConfigKeyAllowGroupMultiplayer
	case "seed":
		key = agentConstant.ConfigKeyAllowGroupSeed
	case "encyclopedia":
		key = agentConstant.ConfigKeyAllowGroupEncyclopedia
	case "system":
		key = agentConstant.ConfigKeyAllowGroupSystem
	default:
		return false
	}
	// 读取配置失败或未配置时视为沿用默认开启（仅业务组覆盖项）；显式配置非布尔值按异常配置默认拒绝。
	trimmed := strings.ToLower(strings.TrimSpace(s.readConfig(key)))
	switch trimmed {
	case "":
		return true
	case "true":
		return true
	case "false":
		return false
	default:
		return false
	}
}
