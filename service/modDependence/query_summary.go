package modDependence

// 文件职责：提供 Mod 安装进度与可用更新的只读摘要查询函数，供 MCP 工具直调适配器使用。
// 使用：cmd/mcpgen 读取函数上的 @MCP 注释并生成 Agent 侧直调闭包，前端仍调用 InstallerService 的列表方法。
// 边界：只组合既有安装器和更新服务结果，不主动启动、恢复或取消安装，不访问市场页面状态。

import "errors"

// HeadlessStatusSummary 职责：描述 get_headless_status 工具返回的无头服务器环境摘要。
// 使用：MCP 工具直调 GetHeadlessStatusSummary 时序列化返回。
// 边界：只返回就绪、进程、端口、存档与问题摘要，不暴露启动命令、日志路径、依赖明细或网络采样。
type HeadlessStatusSummary struct {
	// Ready 职责：表示开服基础环境是否就绪；使用：工具摘要返回；边界：不保证启动后一定成功。
	Ready bool `json:"ready"`
	// NebulaReady 职责：表示 Nebula 依赖是否齐全；使用：工具摘要返回；边界：不代表进程已运行。
	NebulaReady bool `json:"nebulaReady"`
	// ProcessRunning 职责：表示无头服务器进程是否运行；使用：工具摘要返回；边界：只匹配带无头参数的进程。
	ProcessRunning bool `json:"processRunning"`
	// ProcessID 职责：保存无头服务器进程 PID；使用：工具摘要返回；边界：未运行时为 0。
	ProcessID int `json:"processId"`
	// UptimeSeconds 职责：保存无头服务器运行秒数；使用：工具摘要返回；边界：未运行时为 0。
	UptimeSeconds int64 `json:"uptimeSeconds"`
	// HostPort 职责：保存 Nebula 主机监听端口；使用：工具摘要返回；边界：配置缺失时可能为默认值。
	HostPort int `json:"hostPort"`
	// TCPListening 职责：表示 TCP 端口是否监听；使用：工具摘要返回；边界：不代表 UDP 状态。
	TCPListening bool `json:"tcpListening"`
	// UDPListening 职责：表示 UDP 端口是否监听；使用：工具摘要返回；边界：不代表 TCP 状态。
	UDPListening bool `json:"udpListening"`
	// PortListening 职责：表示端口是否有任一协议监听；使用：工具摘要返回；边界：不代表进程健康。
	PortListening bool `json:"portListening"`
	// ServerArchive 职责：保存启动存档参数；使用：工具摘要返回；边界：不校验存档文件是否存在。
	ServerArchive string `json:"serverArchive"`
	// GameDir 职责：保存当前游戏目录；使用：工具摘要返回；边界：未配置时为空。
	GameDir string `json:"gameDir"`
	// Issues 职责：保存阻塞开服或需要关注的问题；使用：工具摘要返回；边界：只来自本地检测规则。
	Issues []string `json:"issues"`
}

// GetHeadlessStatusSummary 职责：返回适合工具消费的无头服务器环境摘要。
// 使用：MCP 工具 get_headless_status 的直调入口；开服页仍调用 HeadlessService.GetEnvironmentStatus。
// 边界：只读复用环境检测并裁剪字段；检测失败时返回服务错误，不伪造状态。
// @MCP:tool
// @MCP:name get_headless_status
// @MCP:group multiplayer
// @MCP:description 查询 Nebula 无头服务器环境与进程状态摘要
// @MCP:displayName 查询无头服务器状态
// @MCP:prompt 适用场景：当用户需要「查询无头服务器状态」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain read
// @MCP:access read
func GetHeadlessStatusSummary(service *HeadlessService) (HeadlessStatusSummary, error) {
	status, err := service.GetEnvironmentStatus()
	if err != nil {
		return HeadlessStatusSummary{}, err
	}
	if status == nil {
		return HeadlessStatusSummary{}, errors.New("未获取到开服状态")
	}
	return HeadlessStatusSummary{
		Ready:          status.Ready,
		NebulaReady:    status.NebulaReady,
		ProcessRunning: status.ProcessRunning,
		ProcessID:      status.ProcessID,
		UptimeSeconds:  status.UptimeSeconds,
		HostPort:       status.HostPort,
		TCPListening:   status.TCPListening,
		UDPListening:   status.UDPListening,
		PortListening:  status.PortListening,
		ServerArchive:  status.ServerArchive,
		GameDir:        status.GameDir,
		Issues:         status.Issues,
	}, nil
}

// InstallProgressSummary 职责：描述单个 Mod 安装进度快照的 MCP 摘要。
// 使用：InstallProgressSummaryList 的 items 元素。
// 边界：只保留包 key、阶段、状态、百分比、消息与是否存在冲突，不返回字节速度或冲突详情。
type InstallProgressSummary struct {
	// PackageKey 职责：保存安装进度所属包 key；使用：模型定位包；边界：与安装器会话 key 一致。
	PackageKey string `json:"packageKey"`
	// Stage 职责：保存当前安装阶段；使用：进度展示；边界：只作展示。
	Stage string `json:"stage"`
	// Status 职责：保存阶段状态文本；使用：进度展示；边界：不作为状态机唯一来源。
	Status string `json:"status"`
	// Percent 职责：保存整体百分比；使用：进度展示；边界：由安装器维护。
	Percent int `json:"percent"`
	// Message 职责：保存用户可读进度说明；使用：模型说明；边界：成功或失败原因以状态与错误返回为准。
	Message string `json:"message"`
	// HasConflict 职责：标记是否存在待处理冲突；使用：提示继续冲突安装；边界：无冲突时省略字段。
	HasConflict bool `json:"hasConflict,omitempty"`
}

// InstallProgressSummaryList 职责：描述 list_install_progress 工具的返回集合。
// 使用：MCP 工具直调 GetInstallProgressSummary 时序列化返回。
// 边界：无快照时 items 为空切片。
type InstallProgressSummaryList struct {
	// Items 职责：保存安装进度摘要列表；使用：工具结果 items 字段；边界：顺序与安装器快照一致。
	Items []InstallProgressSummary `json:"items"`
}

// ModUpdateSummary 职责：描述单个 Thunderstore Mod 可用更新的 MCP 摘要。
// 使用：ModUpdateSummaryList 的 items 元素。
// 边界：只返回旧入口、当前版本、最新版本与目标包 key，不返回完整市场 DTO。
type ModUpdateSummary struct {
	// PackageKey 职责：保存当前已安装包 key；使用：更新工具入参；边界：与已安装摘要 key 一致。
	PackageKey string `json:"packageKey"`
	// CurrentVersion 职责：保存当前安装版本；使用：展示更新前版本；边界：保留原始文本。
	CurrentVersion string `json:"currentVersion"`
	// LatestVersion 职责：保存最新可用版本；使用：展示更新目标；边界：只在严格更高版本时返回。
	LatestVersion string `json:"latestVersion"`
	// TargetPackageKey 职责：保存更新目标包 key；使用：update_mod 的 targetPackageKey；边界：来自最新远端包 DTO。
	TargetPackageKey string `json:"targetPackageKey"`
}

// ModUpdateSummaryList 职责：描述 check_mod_updates 工具的返回集合。
// 使用：MCP 工具直调 GetInstalledModUpdates 时序列化返回。
// 边界：只包含有更新的包摘要与总数，不携带完整索引。
type ModUpdateSummaryList struct {
	// Items 职责：保存可用更新摘要；使用：工具结果 items 字段；边界：无更新时保持空切片。
	Items []ModUpdateSummary `json:"items"`
	// Total 职责：保存可用更新数量；使用：工具结果 total 字段；边界：等于 Items 长度。
	Total int `json:"total"`
}

// GetInstallProgressSummary 职责：返回当前 Mod 安装进度快照的 MCP 摘要集合。
// 使用：MCP 工具 list_install_progress 的直调入口；前端刷新仍调用 ListInstallProgressSnapshots。
// 边界：只读取安装器现有快照，不恢复或重启安装任务。
// @MCP:tool
// @MCP:name list_install_progress
// @MCP:group mod
// @MCP:description 查询安装进度与冲突快照
// @MCP:displayName 查询安装进度
// @MCP:prompt 适用场景：当用户需要「查询安装进度」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain read
// @MCP:access read
func GetInstallProgressSummary(service *InstallerService) (InstallProgressSummaryList, error) {
	snapshots, err := service.ListInstallProgressSnapshots()
	if err != nil {
		return InstallProgressSummaryList{}, err
	}
	items := make([]InstallProgressSummary, 0, len(snapshots))
	for _, snapshot := range snapshots {
		items = append(items, InstallProgressSummary{
			PackageKey:  snapshot.PackageKey,
			Stage:       snapshot.Stage,
			Status:      snapshot.Status,
			Percent:     snapshot.Percent,
			Message:     snapshot.Message,
			HasConflict: snapshot.Conflict != nil,
		})
	}
	return InstallProgressSummaryList{Items: items}, nil
}

// GetInstalledModUpdates 职责：返回已安装 Thunderstore Mod 的可用更新摘要集合。
// 使用：MCP 工具 check_mod_updates 的直调入口；市场页刷新仍调用 CheckInstalledPackageUpdates。
// 边界：复用安装器检查逻辑且不绕过缓存，不执行更新、下载或卸载。
// @MCP:tool
// @MCP:name check_mod_updates
// @MCP:group mod
// @MCP:description 检查已安装 Thunderstore Mod 的可用更新
// @MCP:displayName 检查模组更新
// @MCP:prompt 适用场景：当用户需要「检查模组更新」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain read
// @MCP:access read
func GetInstalledModUpdates(service *InstallerService) (ModUpdateSummaryList, error) {
	updates, err := service.CheckInstalledPackageUpdates(false)
	if err != nil {
		return ModUpdateSummaryList{}, err
	}
	items := make([]ModUpdateSummary, 0, len(updates))
	for _, update := range updates {
		items = append(items, ModUpdateSummary{
			PackageKey:       update.PackageKey,
			CurrentVersion:   update.CurrentVersion,
			LatestVersion:    update.LatestVersion,
			TargetPackageKey: update.LatestPackage.Key,
		})
	}
	return ModUpdateSummaryList{Items: items, Total: len(items)}, nil
}
