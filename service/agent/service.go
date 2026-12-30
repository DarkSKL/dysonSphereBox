package agent

// 文件职责：实现 AgentService 的 Wails 接口、配置读写、权限状态与依赖装配。
// 使用：前端聊天页与设置面板调用本服务；会话循环与工具 Handler 使用同一服务实例。
// 边界：注册与构造不访问数据库、不启动 MCP；不直接实现 Mod、蓝图或联机业务规则。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/core"
	"DysonSphereBox/helper/agent/dsh"
	"DysonSphereBox/helper/agent/llm"
	"DysonSphereBox/helper/agent/localmodel"
	agentMCP "DysonSphereBox/helper/agent/mcp"
	agentSettings "DysonSphereBox/helper/agent/settings"
	agentStore "DysonSphereBox/helper/agent/store"
	"DysonSphereBox/helper/system/account"
	"DysonSphereBox/service/environment"
	"DysonSphereBox/service/factory"
	"DysonSphereBox/service/forum"
	"DysonSphereBox/service/market"
	"DysonSphereBox/service/modDependence"
	"DysonSphereBox/service/multiplayer"
	"DysonSphereBox/service/seed"
	"DysonSphereBox/service/system"
)

// Dependencies 聚合 AgentService 需要复用的既有业务服务实例。
// 使用：service/enter.go 在注册阶段注入 Wails 绑定的同一批实例；边界：不自行构造业务服务。
type Dependencies struct {
	// Factory 职责：量化求解与蓝图生成服务；使用：蓝图工具；边界：复用其 plan 快照与生成串行状态。
	Factory *factory.Service
	// Marketplace 职责：Thunderstore 查询与解析服务；使用：Mod 搜索与安装解析；边界：不绕过来源限制。
	Marketplace *modDependence.MarketplaceService
	// Installer 职责：Mod 安装、更新、卸载与进度服务；使用：Mod 写入工具；边界：不重复实现安装事务。
	Installer *modDependence.InstallerService
	// Headless 职责：无头服务器状态与启停服务；使用：开服工具；边界：不伪造环境准备结果。
	Headless *modDependence.HeadlessService
	// BepInEx 职责：BepInEx 前置框架检测、安装、更新与卸载服务；使用：Mod 前置工具；边界：不越过全局操作锁。
	BepInEx *modDependence.BepInExService
	// Environment 职责：本地资源库管理服务；使用：资源概览、蓝图/存档查询、Mod 启停与蓝图保存；边界：不直接操作文件系统。
	Environment *environment.EnvironmentManagerService
	// Multiplayer 职责：联机控制链路服务；使用：联机查询与房间操作；边界：不处理账号登录与服务器地址。
	Multiplayer *multiplayer.MultiplayerService
	// Logs 职责：系统日志查询与健康服务；使用：系统日志只读工具；边界：不执行删除、导出或打开目录等副作用操作。
	Logs *system.LogService
	// SystemEnvironment 职责：游戏安装目录校验与游戏本体启动服务；使用：open_game 工具；边界：不处理资源库 Mod、蓝图或存档管理。
	SystemEnvironment *system.EnvironmentService
	// Forum 职责：社区论坛业务服务；使用：论坛帖子/回复只读查询与帖子/评论回复写入；边界：不执行发帖、举报、删除或本地文件操作。
	Forum *forum.ForumService
	// Market 职责：社区资源市场业务服务；使用：资源市场筛选查询只读工具；边界：仅调用登录态查询方法，不执行发布、下载或治理操作。
	Market *market.MarketService
	// Seed 职责：地图种子原生计算服务；使用：种子搜索/查询 MCP 工具；边界：不读取文件或数据库。
	Seed *seed.Service
}

// AgentService 是暴露给 Wails 的 AI 助手服务。
// 职责：管理配置、内存会话缓存与 SQLite 持久化、后台对话循环、MCP Host 与异步蓝图任务。
// 边界：会话写入经 helper/agent/store 落库；蓝图任务和运行上下文仍为进程内状态；注册阶段不访问数据库、不启动 MCP。
type AgentService struct {
	// dshAccount 管理独立账号操作，退出时取消浏览器等待，不影响本地模型。
	dshAccount dsh.Manager
	// local 托管本地模型，供会话按需借用，退出时关闭。
	local localmodel.Manager
	// configMu 串行化连接切换与模型请求快照，避免跨厂商混用地址和密钥。不得持有会话锁时等待此锁。
	configMu sync.Mutex
	// Deps 职责：保存注入的业务服务指针；使用：工具 Handler；边界：不作为 Wails 方法暴露。
	Deps Dependencies
	// mu 职责：保护会话集合、全局运行槽位与加载状态；使用：会话读写与运行状态切换；边界：网络与工具调用不持锁。
	mu sync.Mutex
	// sessions 职责：保存会话内存缓存；使用：按 ID 查询，首次访问由 ensureSessionsLoadedLocked 从 SQLite 恢复；边界：最多 DefaultMaxSessions 个。
	sessions map[string]*sessionState
	// sessionsLoaded 职责：标识内存会话是否已从 SQLite 恢复；使用：避免重复加载覆盖运行中状态；边界：由 mu 保护。
	sessionsLoaded bool
	// order 职责：保存会话创建顺序；使用：列表排序与上限淘汰；边界：不包含已删除会话。
	order []string
	// runningID 职责：当前运行会话 ID；使用：全局单飞控制；边界：空表示无会话运行。
	runningID string
	// hostMu 职责：保护 MCP Host 与工具定义；使用：延迟初始化与权限变化重建；边界：不与会话锁嵌套。
	hostMu sync.Mutex
	// host 职责：当前 MCP Host；使用：工具清单与调用；边界：权限变化时关闭重建。
	host *agentMCP.Host
	// hostTools 职责：当前暴露给模型的工具定义；使用：每轮模型请求；边界：随 Host 重建。
	hostTools []llm.ToolDef
	// hostSignature 职责：当前 Host 的可见性签名；使用：检测高级隐藏配置或工具注册集合变化；边界：普通执行权限变化不重建 Host；空表示未初始化。
	hostSignature string
	// visibilityFileOverride 职责：测试注入的高级隐藏配置文件路径；使用：隔离测试文件；边界：生产环境为空时使用环境变量或可执行文件同目录配置。
	visibilityFileOverride string
	// permissionVersion 职责：执行权限配置版本；使用：权限保存后清理提示词缓存；边界：仅进程内递增。
	permissionVersion atomic.Uint64
	// promptCacheMu 职责：保护系统提示词缓存；使用：PromptBuilder 读写缓存；边界：不与会话锁嵌套。
	promptCacheMu sync.Mutex
	// promptCache 职责：按用户、会话与权限/可见性版本缓存动态系统提示词；使用：避免每轮重复拼接；边界：不返回前端、不跨用户共享。
	promptCache map[string]cachedSystemPrompt
	// lastError 职责：最近一次配置、运行或会话持久化错误；使用：状态展示；边界：不包含密钥。
	lastError string
	// idSeq 职责：生成进程内唯一标识；使用：会话、消息、任务 ID；边界：进程重启后重新计数。
	idSeq atomic.Uint64
	// tasks 职责：管理异步蓝图任务；使用：蓝图工具；边界：受 tasks.mu 保护。
	tasks blueprintTaskStore
	// seedTasks 职责：管理异步种子搜索/查询任务；使用：种子工具与任务卡片；边界：受 seedTasks.mu 保护。
	seedTasks seedTaskStore
	// noticeMu 职责：保护任务归属与终态通知去重元数据；使用：通知路由与自动恢复；边界：不与会话锁嵌套。
	noticeMu sync.Mutex
	// noticeRecords 职责：按任务 ID 保存创建会话归属与终态处理标记；使用：过期后仍能路由通知；边界：有界保留。
	noticeRecords map[string]*taskNoticeRecord
	// noticeOrder 职责：任务通知归属元数据保留顺序；使用：容量裁剪；边界：不包含蓝图内容。
	noticeOrder []string
	// planMu 职责：保护蓝图量化方案缓存；使用：solve_production 登记与后台生成读取；边界：不与会话锁或 tasks 锁嵌套。
	planMu sync.Mutex
	// plans 职责：按 planId 保存最近求解结果副本；使用：构造生成请求；边界：仅进程内，最多 16 个，不发送给模型。
	plans map[string]cachedProductionPlan
	// planOrder 职责：方案缓存创建顺序；使用：容量淘汰最旧方案；边界：删除时同步移除。
	planOrder []string
	// closed 职责：标识服务是否已关闭；使用：拒绝关闭后的新运行；边界：由 mu 保护。
	closed bool
}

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

// tasksExtensionEnabled 判断 MCP Tasks 扩展是否启用。
// 使用：ensureHost；边界：未配置时默认启用，配置 false 时降级为旧工具返回结构。
func (s *AgentService) tasksExtensionEnabled() bool {
	return s.readBoolConfigDefault(agentConstant.ConfigKeyTasksExtensionEnabled, true)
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
	profile := s.providerProfiles()[provider]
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
	lastError := s.lastError
	s.mu.Unlock()
	return StatusDTO{
		Version:               core.Version,
		Configured:            strings.TrimSpace(cfg.BaseURL) != "" && strings.TrimSpace(cfg.Model) != "",
		Model:                 cfg.Model,
		Provider:              settings.Provider,
		BaseURL:               cfg.BaseURL,
		AllowModWrite:         settings.AllowModWrite,
		AllowBlueprintWrite:   settings.AllowBlueprintWrite,
		AllowMultiplayerWrite: settings.AllowMultiplayerWrite,
		AllowCommunity:        settings.AllowCommunity,
		SessionCount:          sessionCount,
		RunningSessionID:      runningID,
		ToolCount:             len(s.enabledToolSpecs()),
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

// SaveSettings 校验并保存模型连接与权限设置。
// 使用：前端设置面板保存时调用；边界：按厂商独立保存档案，APIKey 为空仅在同厂商且 Base URL 未变化时保留旧值，逐项写入失败时按旧值补偿。
func (s *AgentService) SaveSettings(req SaveSettingsRequest) (SettingsDTO, error) {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	return s.saveSettings(req, "", nil)
}

// SelectModel 切换已保存的厂商及模型，供主控选择器使用。地址过期时拒绝切换，密钥与权限沿用后端配置。
func (s *AgentService) SelectModel(provider, baseURL, model, effort string) (SettingsDTO, error) {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	settings, err := s.GetSettings()
	if err != nil {
		return SettingsDTO{}, err
	}
	if provider == agentConstant.AccountProvider {
		if !account.SessionState().Authenticated {
			return SettingsDTO{}, errors.New("请先登录 DysonSphereBox 账号")
		}
		return s.saveSettings(SaveSettingsRequest{
			Provider: provider, Model: model,
			AllowModWrite: settings.AllowModWrite, AllowCommunity: settings.AllowCommunity,
			AllowBlueprintWrite: settings.AllowBlueprintWrite, AllowMultiplayerWrite: settings.AllowMultiplayerWrite,
		}, effort, nil)
	}
	if provider == agentConstant.DSHProvider {
		if !s.dshAccount.HasCredentials() {
			return SettingsDTO{}, errors.New("请先绑定 DeepSeek 账号")
		}
		return s.saveSettings(SaveSettingsRequest{
			Provider: provider, Model: model,
			AllowModWrite: settings.AllowModWrite, AllowCommunity: settings.AllowCommunity,
			AllowBlueprintWrite: settings.AllowBlueprintWrite, AllowMultiplayerWrite: settings.AllowMultiplayerWrite,
		}, effort, nil)
	}
	if strings.TrimSpace(model) == "" || strings.TrimSpace(baseURL) == "" {
		return SettingsDTO{}, errors.New("请先配置模型服务")
	}
	switch effort {
	case "", "default", "none", "minimal", "low", "medium", "high", "xhigh", "max":
	default:
		return SettingsDTO{}, errors.New("无效的思考等级")
	}
	for _, profile := range settings.Profiles {
		if profile.Provider == provider && agentSettings.SameBaseURL(profile.BaseURL, baseURL) {
			if len(profile.Models) > 0 {
				valid := false
				for _, item := range profile.Models {
					if item.ID == model && (effort == "" || effort == "default" || item.Levels[effort] != "") {
						valid = true
					}
				}
				if !valid {
					return SettingsDTO{}, errors.New("模型或思考等级不在已配置列表中")
				}
			}
			return s.saveSettings(SaveSettingsRequest{
				Provider: provider, BaseURL: profile.BaseURL, Model: model,
				AllowModWrite: settings.AllowModWrite, AllowCommunity: settings.AllowCommunity,
				AllowBlueprintWrite: settings.AllowBlueprintWrite, AllowMultiplayerWrite: settings.AllowMultiplayerWrite,
			}, effort, nil)
		}
	}
	return SettingsDTO{}, errors.New("模型服务配置已变化，请重新打开选择器")
}

// saveSettings 统一保存设置和主控选择。空等级保留原值，显式默认清除该模型的覆盖。
func (s *AgentService) saveSettings(req SaveSettingsRequest, effort string, edited *agentSettings.Profile) (SettingsDTO, error) {
	if core.GLOBAL.DB == nil {
		return SettingsDTO{}, errors.New("数据库尚未就绪")
	}
	provider, err := s.normalizeProvider(req.Provider)
	if err != nil {
		return SettingsDTO{}, err
	}
	baseURL := ""
	if provider == agentConstant.DSHProvider {
		baseURL = agentConstant.DSHAddress
	} else if provider != agentConstant.AccountProvider {
		baseURL, err = s.normalizeBaseURL(req.BaseURL, true)
		if err != nil {
			return SettingsDTO{}, err
		}
	}
	modelName := strings.TrimSpace(req.Model)
	if provider == agentConstant.LocalProvider {
		root, err := localmodel.Root()
		if err != nil {
			return SettingsDTO{}, err
		}
		if err = localmodel.CheckModel(root, modelName); err != nil {
			return SettingsDTO{}, err
		}
		baseURL, req.APIKey, effort = agentConstant.LocalAddress, "", ""
	}
	if len(modelName) > 200 {
		return SettingsDTO{}, errors.New("模型名称过长")
	}
	var accountSelection, dshSelection string
	if provider == agentConstant.AccountProvider {
		if effort == "" {
			effort = req.Effort
		}
		selection, err := s.resolveAccountSelection(modelName, effort)
		if err != nil {
			return SettingsDTO{}, err
		}
		encoded, err := json.Marshal(selection)
		if err != nil {
			return SettingsDTO{}, errors.New("保存账号模型选择失败")
		}
		accountSelection, modelName, req.APIKey = string(encoded), selection.Model, ""
	}
	if provider == agentConstant.DSHProvider {
		if effort == "" {
			effort = req.Effort
		}
		selection, err := s.resolveDSHSelection(modelName, effort)
		if err != nil {
			return SettingsDTO{}, err
		}
		encoded, err := json.Marshal(selection)
		if err != nil {
			return SettingsDTO{}, errors.New("保存 DeepSeek 模型选择失败")
		}
		dshSelection, modelName, req.APIKey = string(encoded), selection.Model, ""
	}
	apiKeyInput := strings.TrimSpace(req.APIKey)
	if len(apiKeyInput) > 4096 {
		return SettingsDTO{}, errors.New("API Key 过长")
	}
	oldCfg := s.llmConfig()
	oldProvider := s.activeProvider()
	oldMod := s.readBoolConfig(agentConstant.ConfigKeyAllowModWrite)
	oldBlueprint := s.readBoolConfig(agentConstant.ConfigKeyAllowBlueprintWrite)
	oldMultiplayer := s.readBoolConfig(agentConstant.ConfigKeyAllowMultiplayerWrite)
	oldCommunity := s.readBoolConfig(agentConstant.ConfigKeyAllowCommunity)
	storedProfiles := s.providerProfiles()
	oldProfilesEncoded, err := agentSettings.Encode(storedProfiles)
	if err != nil {
		return SettingsDTO{}, fmt.Errorf("读取模型服务配置失败：%w", err)
	}
	profiles := agentSettings.Clone(storedProfiles)
	// 先同步旧激活厂商的档案，再切换或覆盖目标厂商，避免切换后丢失原厂商配置。
	if oldProvider != agentConstant.AccountProvider && oldProvider != agentConstant.DSHProvider && oldProvider != agentConstant.LocalProvider && (oldCfg.BaseURL != "" || oldCfg.Model != "" || oldCfg.APIKey != "") {
		old := profiles[oldProvider]
		old.BaseURL, old.Model, old.APIKey = oldCfg.BaseURL, oldCfg.Model, oldCfg.APIKey
		profiles[oldProvider] = old
	}
	if edited != nil {
		profiles[provider] = *edited
	}
	apiKey := apiKeyInput
	delete(profiles, agentConstant.AccountProvider)
	delete(profiles, agentConstant.DSHProvider)
	if apiKey == "" && provider != agentConstant.AccountProvider && provider != agentConstant.DSHProvider {
		if profile, ok := profiles[provider]; ok && agentSettings.SameBaseURL(profile.BaseURL, baseURL) {
			apiKey = profile.APIKey
		}
	}
	efforts := profiles[provider].Efforts
	if !agentSettings.SameBaseURL(profiles[provider].BaseURL, baseURL) {
		efforts = nil
	}
	if effort == "default" {
		delete(efforts, modelName)
	} else if effort != "" {
		if efforts == nil {
			efforts = map[string]string{}
		}
		efforts[modelName] = effort
	}
	if provider != agentConstant.AccountProvider && provider != agentConstant.DSHProvider && provider != agentConstant.LocalProvider {
		profile := profiles[provider]
		profile.Efforts, profile.BaseURL, profile.Model, profile.APIKey = efforts, baseURL, modelName, apiKey
		profiles[provider] = profile
	}
	profilesEncoded, err := agentSettings.Encode(profiles)
	if err != nil {
		return SettingsDTO{}, fmt.Errorf("序列化模型服务配置失败：%w", err)
	}
	type configWrite struct {
		key   string
		value string
	}
	writes := []configWrite{
		{agentConstant.ConfigKeyProvider, provider},
		{agentConstant.ConfigKeyProviderProfiles, profilesEncoded},
		{agentConstant.ConfigKeyBaseURL, baseURL},
		{agentConstant.ConfigKeyModel, modelName},
		{agentConstant.ConfigKeyAPIKey, apiKey},
		{agentConstant.ConfigKeyAllowModWrite, fmt.Sprintf("%t", req.AllowModWrite)},
		{agentConstant.ConfigKeyAllowBlueprintWrite, fmt.Sprintf("%t", req.AllowBlueprintWrite)},
		{agentConstant.ConfigKeyAllowMultiplayerWrite, fmt.Sprintf("%t", req.AllowMultiplayerWrite)},
		{agentConstant.ConfigKeyAllowCommunity, fmt.Sprintf("%t", req.AllowCommunity)},
	}
	rollback := []string{
		oldProvider,
		oldProfilesEncoded,
		s.readConfig(agentConstant.ConfigKeyBaseURL),
		s.readConfig(agentConstant.ConfigKeyModel),
		s.readConfig(agentConstant.ConfigKeyAPIKey),
		fmt.Sprintf("%t", oldMod),
		fmt.Sprintf("%t", oldBlueprint),
		fmt.Sprintf("%t", oldMultiplayer),
		fmt.Sprintf("%t", oldCommunity),
	}
	if accountSelection != "" {
		writes = append(writes, configWrite{accountModelSelectionKey, accountSelection})
		rollback = append(rollback, s.readConfig(accountModelSelectionKey))
	}
	if dshSelection != "" {
		writes = append(writes, configWrite{agentConstant.ConfigKeyDSHSelection, dshSelection})
		rollback = append(rollback, s.readConfig(agentConstant.ConfigKeyDSHSelection))
	}
	written := 0
	for _, item := range writes {
		if err := s.configUnit(item.key).Set(item.value); err != nil {
			// 补偿已写入项，避免部分保存留下不一致配置。
			for index := 0; index < written; index++ {
				_ = s.configUnit(writes[index].key).Set(rollback[index])
			}
			return SettingsDTO{}, fmt.Errorf("保存设置失败：%w", err)
		}
		written++
	}
	// 权限开关保存后立即递增版本、清空提示词缓存并中止来源权限已关闭的运行中异步任务。
	s.permissionVersion.Add(1)
	s.clearPromptCache()
	s.cancelUnauthorizedAsyncTasks()
	s.mu.Lock()
	s.lastError = ""
	s.mu.Unlock()
	return s.settingsFromConfig(s.llmConfig()), nil
}

// GetBlueprintTask 返回指定异步蓝图任务摘要。
// 使用：聊天页收到 agent:taskUpdated 后刷新任务卡片；边界：任务不存在或已过期返回错误。
func (s *AgentService) GetBlueprintTask(taskID string) (BlueprintTaskDTO, error) {
	id := strings.TrimSpace(taskID)
	if id == "" {
		return BlueprintTaskDTO{}, errors.New("任务 ID 不能为空")
	}
	task, ok := s.tasks.get(id)
	s.processRetiredTasks()
	if !ok {
		return BlueprintTaskDTO{}, errors.New("蓝图任务不存在或已过期")
	}
	return task.taskDTO(), nil
}

// ListBlueprintTasks 返回当前内存中的异步蓝图任务列表。
// 使用：聊天页挂载或激活时恢复任务卡片；边界：最多 MaxBlueprintTasks 条，不含完整蓝图。
func (s *AgentService) ListBlueprintTasks() []BlueprintTaskDTO {
	tasks := s.tasks.list()
	s.processRetiredTasks()
	result := make([]BlueprintTaskDTO, 0, len(tasks))
	for _, task := range tasks {
		result = append(result, task.taskDTO())
	}
	return result
}

// ListTools 返回经过高级隐藏过滤后的工具清单与当前执行权限状态。
// 使用：前端设置或能力展示；边界：不初始化 MCP Host，不执行工具；隐藏工具与隐藏配置不暴露给前端，受限工具仍展示但 Enabled=false。
func (s *AgentService) ListTools() ([]ToolInfoDTO, error) {
	snapshot, err := s.loadVisibilitySnapshot()
	if err != nil {
		return nil, err
	}
	specs := s.visibleToolSpecs()
	result := make([]ToolInfoDTO, 0, len(specs))
	for _, spec := range specs {
		enabled := s.isToolAvailable(spec, snapshot)
		status := "disabled"
		if enabled {
			status = "enabled"
		} else if !s.groupPermissionEnabled(spec.Group) {
			status = "group_disabled"
		}
		result = append(result, ToolInfoDTO{
			Name:          spec.Name,
			DisplayName:   toolDisplayName(spec),
			Description:   spec.Description,
			Group:         spec.Group,
			GroupName:     toolGroupDisplayName(spec.Group),
			Domain:        spec.Domain,
			ReadOnly:      spec.ReadOnly,
			Destructive:   spec.Destructive,
			Enabled:       enabled,
			PermissionKey: status,
		})
	}
	return result, nil
}

// emptySessionLocked 查找最近更新的空白会话。
// 使用：CreateSession 复用空白会话；边界：必须持有 s.mu，仅返回无消息、无待合并任务通知且未运行的会话。
func (s *AgentService) emptySessionLocked() *sessionState {
	var result *sessionState
	for _, id := range s.order {
		state, ok := s.sessions[id]
		if !ok || state == nil {
			continue
		}
		if state.running || len(state.messages) > 0 || len(state.pendingTaskNotices) > 0 {
			continue
		}
		if result == nil || state.updatedAt > result.updatedAt {
			result = state
		}
	}
	return result
}

// CreateSession 创建空会话；已有空白会话时直接复用。
// 使用：前端点击新建会话；边界：超过 DefaultMaxSessions 时拒绝，标题为空时先用占位标题并等待首条用户任务命名。
func (s *AgentService) CreateSession(title string) (SessionDTO, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return SessionDTO{}, errors.New("AI 助手正在关闭")
	}
	if err := s.ensureSessionsLoadedLocked(); err != nil {
		return SessionDTO{}, err
	}
	if s.sessions == nil {
		s.sessions = map[string]*sessionState{}
	}
	trimmed := strings.TrimSpace(title)
	// 未指定标题的新建请求复用已有空白会话，避免堆积多个空对话。
	if trimmed == "" {
		if existing := s.emptySessionLocked(); existing != nil {
			return existing.toDTO(), nil
		}
	}
	if len(s.sessions) >= agentConstant.DefaultMaxSessions {
		return SessionDTO{}, fmt.Errorf("会话数量已达上限（%d 个），请删除旧会话后再试", agentConstant.DefaultMaxSessions)
	}
	now := time.Now().UnixMilli()
	if len([]rune(trimmed)) > 60 {
		trimmed = string([]rune(trimmed)[:60])
	}
	autoTitle := trimmed == ""
	if autoTitle {
		trimmed = fmt.Sprintf("新对话 %d", len(s.order)+1)
	}
	state := &sessionState{
		id:        s.nextID("session"),
		title:     trimmed,
		autoTitle: autoTitle,
		status:    agentConstant.StatusIdle,
		createdAt: now,
		updatedAt: now,
	}
	if err := agentStore.CreateSession(state.toModel(now)); err != nil {
		return SessionDTO{}, err
	}
	s.sessions[state.id] = state
	s.order = append(s.order, state.id)
	return state.toDTO(), nil
}

// ListSessions 返回会话摘要列表。
// 使用：前端聊天页侧栏；边界：最近更新在前，不包含消息内容。
func (s *AgentService) ListSessions() []SessionSummaryDTO {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureSessionsLoadedLocked(); err != nil {
		s.lastError = err.Error()
		return []SessionSummaryDTO{}
	}
	result := make([]SessionSummaryDTO, 0, len(s.sessions))
	for _, id := range s.order {
		state, ok := s.sessions[id]
		if !ok {
			continue
		}
		result = append(result, SessionSummaryDTO{
			ID:           state.id,
			Title:        state.title,
			Running:      state.running,
			Status:       state.status,
			MessageCount: len(state.messages),
			UpdatedAt:    state.updatedAt,
		})
	}
	// 简单按更新时间倒序，避免依赖数据库排序。
	for i := 0; i < len(result); i++ {
		for j := i + 1; j < len(result); j++ {
			if result[j].UpdatedAt > result[i].UpdatedAt {
				result[i], result[j] = result[j], result[i]
			}
		}
	}
	return result
}

// GetSession 返回完整会话快照。
// 使用：前端选择会话与收到事件后刷新；边界：不存在时返回明确错误。
func (s *AgentService) GetSession(sessionID string) (SessionDTO, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureSessionsLoadedLocked(); err != nil {
		return SessionDTO{}, err
	}
	state, ok := s.sessions[strings.TrimSpace(sessionID)]
	if !ok {
		return SessionDTO{}, errors.New("会话不存在")
	}
	return state.toDTO(), nil
}

// CancelSession 取消指定会话的当前运行。
// 使用：前端停止按钮；边界：无进行中任务时幂等成功。
func (s *AgentService) CancelSession(sessionID string) error {
	s.mu.Lock()
	if err := s.ensureSessionsLoadedLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	state, ok := s.sessions[strings.TrimSpace(sessionID)]
	if !ok {
		s.mu.Unlock()
		return errors.New("会话不存在")
	}
	state.autoResumePaused = true
	state.autoResumePending = false
	state.autoResumeQueuedAt = 0
	cancel := state.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

// DeleteSession 删除会话。
// 使用：前端删除会话；边界：运行中会话先取消再移除，不阻塞等待后台循环退出。
func (s *AgentService) DeleteSession(sessionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureSessionsLoadedLocked(); err != nil {
		return err
	}
	id := strings.TrimSpace(sessionID)
	state, ok := s.sessions[id]
	if !ok {
		return errors.New("会话不存在")
	}
	if state.cancel != nil {
		state.cancel()
	}
	if err := agentStore.DeleteSession(id); err != nil {
		return err
	}
	delete(s.sessions, id)
	for index, existing := range s.order {
		if existing == id {
			s.order = append(s.order[:index], s.order[index+1:]...)
			break
		}
	}
	if s.runningID == id {
		s.runningID = ""
	}
	return nil
}

// Shutdown 取消全部运行会话并关闭 MCP Host。
// 使用：app.go 退出流程在关闭数据库前调用；边界：不等待长任务无限阻塞，关闭失败不阻塞退出。
func (s *AgentService) Shutdown() {
	s.dshAccount.Stop(true)
	s.mu.Lock()
	s.closed = true
	for _, state := range s.sessions {
		if state.cancel != nil {
			state.cancel()
		}
	}
	s.mu.Unlock()
	for _, taskID := range s.tasks.cancelAll() {
		s.emitTaskUpdated(taskID)
	}
	_ = s.local.Stop(true)
	s.processRetiredTasks()
	for _, taskID := range s.seedTasks.cancelAll() {
		s.emitSeedTaskUpdated(taskID)
	}
	s.processRetiredSeedTasks()
	s.hostMu.Lock()
	if s.host != nil {
		_ = s.host.Close()
		s.host = nil
	}
	s.hostTools = nil
	s.hostSignature = ""
	s.hostMu.Unlock()
	s.permissionVersion.Add(1)
	s.clearPromptCache()
}

// hostSignatureForConfig 计算当前可见性配置下的 Host 签名。
// 使用：检测高级隐藏配置或注册工具集合变化后重建 MCP Host；边界：普通执行权限关闭不改变注册集合，仅由网关实时拒绝；不包含密钥。
func (s *AgentService) hostSignatureForConfig() string {
	signature, err := s.visibilitySignature()
	if err != nil {
		return ""
	}
	return signature
}

// ensureHost 按当前可见性延迟构建或重建 MCP Host 与模型工具定义。
// 使用：会话循环开始前调用；边界：非隐藏工具始终注册（包括受限工具）以统一返回权限错误；隐藏工具不注册；配置异常返回中文错误。
func (s *AgentService) ensureHost(ctx context.Context) error {
	signature, err := s.visibilitySignature()
	if err != nil {
		return fmt.Errorf("读取工具可见性配置失败：%w", err)
	}
	s.hostMu.Lock()
	defer s.hostMu.Unlock()
	if s.host != nil && s.hostSignature == signature {
		return nil
	}
	if s.host != nil {
		_ = s.host.Close()
		s.host = nil
		s.hostTools = nil
	}
	specs := s.visibleToolSpecs()
	mcpSpecs := make([]agentMCP.ToolSpec, 0, len(specs))
	groups := make(map[string]string, len(specs))
	for _, spec := range specs {
		groups[spec.Name] = spec.Group
		mcpSpecs = append(mcpSpecs, agentMCP.ToolSpec{
			Name:        spec.Name,
			Description: spec.Description,
			ReadOnly:    spec.ReadOnly,
			Destructive: spec.Destructive,
			InputSchema: spec.InputSchema,
			Handler:     spec.Handler,
		})
	}
	hostOptions := agentMCP.HostOptions{
		TasksEnabled: s.tasksExtensionEnabled(),
		Authorize:    s.authorizeMCPToolCall,
		Tasks: agentMCP.TaskHandlers{
			Get:            s.getMCPTask,
			Update:         s.updateMCPTask,
			Cancel:         s.cancelMCPTask,
			CanSubscribe:   s.canSubscribeMCPTask,
			OnNotification: s.handleTaskNotification,
		},
	}
	// Host 连接生命周期由 Host.Close 管理，不绑定单次对话回合的取消上下文，避免回合结束关闭后台任务订阅。
	host, err := agentMCP.NewHost(context.Background(), core.Version, mcpSpecs, hostOptions)
	if err != nil {
		return err
	}
	for _, task := range s.tasks.list() {
		if !task.terminal() {
			host.WatchTask(task.ID)
		}
	}
	for _, task := range s.seedTasks.list() {
		if !task.terminal() {
			host.WatchTask(task.ID)
		}
	}
	definitions, err := host.Tools(ctx)
	if err != nil {
		_ = host.Close()
		return err
	}
	tools := make([]llm.ToolDef, 0, len(definitions))
	for _, definition := range definitions {
		tools = append(tools, llm.ToolDef{
			Group:       groups[definition.Name],
			Name:        definition.Name,
			Description: definition.Description,
			Parameters:  definition.InputSchema,
		})
	}
	s.host = host
	s.hostTools = tools
	s.hostSignature = signature
	return nil
}

// callMCPTool 通过当前 Host 调用工具。
// 使用：runLoop 执行模型 tool_calls；边界：Host 未初始化或协议错误返回错误，工具失败由 isError 表达。
func (s *AgentService) callMCPTool(ctx context.Context, name string, arguments json.RawMessage) (string, bool, error) {
	s.hostMu.Lock()
	host := s.host
	s.hostMu.Unlock()
	if host == nil {
		return "", true, errors.New("MCP Host 未初始化")
	}
	return host.Call(ctx, name, arguments)
}

// llmToolDefs 返回当前 Host 缓存的全量可见工具定义副本。
// 使用：工具目录过滤与回归测试；边界：包含非隐藏但当前受限的工具定义，模型请求前必须再经过 currentToolDefs 过滤。
func (s *AgentService) llmToolDefs() []llm.ToolDef {
	s.hostMu.Lock()
	defer s.hostMu.Unlock()
	result := make([]llm.ToolDef, len(s.hostTools))
	copy(result, s.hostTools)
	return result
}

// currentToolDefs 返回本轮允许发送给模型的可执行工具定义。
// 使用：runLoop 每轮构造工具目录；边界：实时结合高级隐藏与执行权限，关闭权限或隐藏变更后下一轮立即生效，不需要新建会话。
func (s *AgentService) currentToolDefs() []llm.ToolDef {
	snapshot, err := s.loadVisibilitySnapshot()
	if err != nil {
		return nil
	}
	specByName := make(map[string]toolSpec)
	for _, spec := range s.allToolSpecs() {
		specByName[spec.Name] = spec
	}
	cached := s.llmToolDefs()
	result := make([]llm.ToolDef, 0, len(cached))
	for _, definition := range cached {
		spec, exists := specByName[definition.Name]
		if !exists || snapshot.isHidden(spec) || !s.isToolAvailable(spec, snapshot) {
			continue
		}
		if definition.Group == "" {
			definition.Group = spec.Group
		}
		result = append(result, definition)
	}
	return result
}
