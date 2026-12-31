package environment

// 文件职责：提供环境概览的只读摘要查询与 DTO，供 MCP 工具直调适配器使用。
// 使用：cmd/mcpgen 读取函数上的 @MCP 注释并生成 Agent 侧直调闭包，前端仍直接调用 EnvironmentManagerService.GetOverview。
// 边界：只组合现有环境概览结果，不扫描额外目录、不修改文件或数据库，也不扩大 Wails 绑定方法面。

// EnvironmentRootSummary 职责：描述 MCP 工具返回的单个环境根目录摘要。
// 使用：EnvironmentOverviewSummary 的 modRoot、blueprintRoot 与 saveRoot 字段。
// 边界：只保留 path、exists、needConfirm 三项，不暴露路径来源、置信度或诊断消息。
type EnvironmentRootSummary struct {
	// Path 职责：保存解析出的根目录路径；使用：工具摘要返回；边界：目录不可用时为空。
	Path string `json:"path"`
	// Exists 职责：标记根目录当前是否存在；使用：工具摘要返回；边界：存在不代表具备写权限。
	Exists bool `json:"exists"`
	// NeedConfirm 职责：标记写入前是否需要用户确认；使用：工具摘要返回；边界：只读查询仍可返回路径。
	NeedConfirm bool `json:"needConfirm"`
}

// EnvironmentOverviewSummary 职责：描述 list_environment_overview 的输入结果。
// 使用：MCP 工具直调 GetEnvironmentOverviewSummary 时序列化返回。
// 边界：只包含资源计数、三个根目录摘要与首次同步预览，不返回 AppDataRoot 或完整目录列表。
type EnvironmentOverviewSummary struct {
	// LibraryCounts 职责：保存资源库 Mod、蓝图、文件夹与存档计数；使用：工具摘要返回；边界：只统计当前扫描结果。
	LibraryCounts EnvironmentLibraryCounts `json:"libraryCounts"`
	// ModRoot 职责：保存 Mod 根目录摘要；使用：工具摘要返回；边界：不返回来源与置信度。
	ModRoot EnvironmentRootSummary `json:"modRoot"`
	// BlueprintRoot 职责：保存蓝图根目录摘要；使用：工具摘要返回；边界：不返回来源与置信度。
	BlueprintRoot EnvironmentRootSummary `json:"blueprintRoot"`
	// SaveRoot 职责：保存存档根目录摘要；使用：工具摘要返回；边界：不返回来源与置信度。
	SaveRoot EnvironmentRootSummary `json:"saveRoot"`
	// InitialSync 职责：保存首次同步预览摘要；使用：工具摘要返回；边界：只预览，不执行纳管。
	InitialSync EnvironmentInitialSyncPreview `json:"initialSync"`
}

// GetEnvironmentOverviewSummary 职责：返回适合工具消费的环境概览摘要。
// 使用：MCP 工具 list_environment_overview 的直调入口；前端页面仍调用 GetOverview。
// 边界：只读调用 GetOverview 并裁剪根目录字段；根目录未确认时不创建目录。
// @MCP:tool
// @MCP:name list_environment_overview
// @MCP:group system
// @MCP:description 获取本地资源库 Mod、蓝图、存档数量与环境目录摘要
// @MCP:displayName 查询资源库概览
// @MCP:prompt 适用场景：当用户需要「查询资源库概览」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain read
// @MCP:access read
func GetEnvironmentOverviewSummary(service *EnvironmentManagerService) (EnvironmentOverviewSummary, error) {
	overview, err := service.GetOverview()
	if err != nil {
		return EnvironmentOverviewSummary{}, err
	}
	return EnvironmentOverviewSummary{
		LibraryCounts: overview.LibraryCounts,
		ModRoot: EnvironmentRootSummary{
			Path:        overview.ModRoot.Path,
			Exists:      overview.ModRoot.Exists,
			NeedConfirm: overview.ModRoot.NeedConfirm,
		},
		BlueprintRoot: EnvironmentRootSummary{
			Path:        overview.BlueprintRoot.Path,
			Exists:      overview.BlueprintRoot.Exists,
			NeedConfirm: overview.BlueprintRoot.NeedConfirm,
		},
		SaveRoot: EnvironmentRootSummary{
			Path:        overview.SaveRoot.Path,
			Exists:      overview.SaveRoot.Exists,
			NeedConfirm: overview.SaveRoot.NeedConfirm,
		},
		InitialSync: overview.InitialSync,
	}, nil
}
