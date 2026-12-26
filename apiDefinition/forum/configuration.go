// Package forum 定义社区论坛与服务端交互及 Wails 绑定的请求、响应与本地文件/草稿 DTO。
// 使用：由 service/forum、helper/forum 及前端 Wails 生成绑定共同引用。
// 边界：仅承载接口契约与桌面编排数据结构，不声明数据库持久化模型或业务方法。
package forum

// 文件职责：声明论坛会话查询、分类、封面预设与发布限制。
// 使用：论坛页面初始化和编辑器预检时读取这些配置。
// 边界：会话键仅供本机校验，旧服务端缺失的限制由调用方回退。

// SessionRequest 描述仅依赖已验证会话的查询请求。
// 职责：携带前端当前账号会话键给 Go 侧会话守卫核对。
// 使用：Categories、MyOverview、ListLocalDrafts 等调用。
// 边界：SessionKey 仅在本机核对，不发送到服务端。
type SessionRequest struct {
	// SessionKey 职责：前端当前已验证账号作用域键；使用：防止切号后错绑旧请求；边界：不透传远端。
	SessionKey string `json:"sessionKey"`
	// Force 职责：显式刷新读取；使用：Wails 调用方跳过进程内快照；边界：仅用于客户端请求策略。
	Force bool `json:"force,omitempty"`
	// SnapshotOnly 职责：回读 Go 快照；使用：轻事件投影；边界：未命中不联网。
	SnapshotOnly bool `json:"snapshotOnly,omitempty"`
}

// Category 描述服务端返回的论坛分类。
// 职责：承载分类 ID、编码、名称、排序与启用状态。
// 使用：列表筛选栏和发帖分类选择器渲染。
// 边界：分类列表来自服务端，前端不写死枚举。
type Category struct {
	// ID 职责：分类唯一正整数标识；使用：发帖与筛选传参；边界：正整数。
	ID uint `json:"id"`
	// Code 职责：分类稳定编码；使用：辅助识别；边界：服务端维护。
	Code string `json:"code"`
	// Name 职责：分类展示名称；使用：界面展示；边界：非空文本。
	Name string `json:"name"`
	// Sort 职责：分类排序权重；使用：展示顺序；边界：服务端已排序。
	Sort int `json:"sort"`
	// Enabled 职责：分类是否启用；使用：旧帖可能引用已停用分类；边界：发帖仅可选启用分类。
	Enabled bool `json:"enabled"`
}

// CoverPresetItem 职责：描述一款官方封面；使用：编辑器按组渲染；边界：不包含文件数据。
type CoverPresetItem struct {
	// ID 职责：标识预设；使用：提交 coverPreset；边界：仅允许白名单。
	ID string `json:"id"`
	// Group 职责：标识分组；使用：筛选封面；边界：不参与计费。
	Group string `json:"group"`
	// GroupName 职责：分组展示名；使用：选盘标签；边界：不作为标识。
	GroupName string `json:"groupName"`
	// Name 职责：封面名称；使用：预览与选择；边界：仅供展示。
	Name string `json:"name"`
	// LightURL 职责：提供昼版图；使用：随查看者主题选择；边界：相对服务器地址。
	LightURL string `json:"lightUrl"`
	// DarkURL 职责：提供夜版图；使用：随查看者主题选择；边界：相对服务器地址。
	DarkURL string `json:"darkUrl"`
}

// CoverPresetsResult 职责：承载官方封面列表；使用：客户端读取与缓存；边界：旧服允许空列表。
type CoverPresetsResult struct {
	// List 职责：按服务端顺序提供预设；使用：选择面板；边界：不可用时返回空数组。
	List []CoverPresetItem `json:"list"`
}

// ForumLimits 汇总 GET /client/forum/limits 返回的论坛生效限制配置。
// 职责：作为客户端前后端统一的动态配置快照载体。
// 使用：ForumService.Limits 与 helper/forum.ActiveLimits 返回。
// 边界：旧版服务端返回 404 时由客户端回退内置默认值，不阻塞论坛使用。
type ForumLimits struct {
	// Precheck 职责：提供动态发布前置门槛；使用：作者侧界面；边界：缺省时兼容历史响应。
	Precheck *ForumPrecheck `json:"precheck,omitempty"`
	// Quota 职责：返回账号实际占用与扩容后上限；使用：发帖和回复预检；边界：旧服务端可缺省。
	Quota *Quota      `json:"quota,omitempty"`
	Post  PostLimits  `json:"post"`
	Reply ReplyLimits `json:"reply"`
	Files FileLimits  `json:"files"`
	// CoCreatorPrivileges 职责：投影本人创作权益；使用：论坛写作提示；边界：旧服务端可省略。
	CoCreatorPrivileges []string `json:"coCreatorPrivileges,omitempty"`
	// GovernanceCapabilities 职责：投影版务操作可用态；使用：论坛动作；边界：旧服务端可省略。
	GovernanceCapabilities *GovernanceCapabilities `json:"governanceCapabilities,omitempty"`
	// MuteStatus 职责：提供本人禁言状态；使用：发帖和回复入口；边界：旧服务端可省略。
	MuteStatus *MuteStatus `json:"muteStatus,omitempty"`
}

// ForumPrecheck 职责：承载有效字符门槛；使用：提交前自检；边界：缺省时前端使用默认值。
type ForumPrecheck struct {
	// PostTitleMinChars 职责：帖子标题门槛；使用：作者侧界面；边界：缺省时兼容历史响应。
	PostTitleMinChars *int `json:"postTitleMinChars,omitempty"`
	// PostBodyMinChars 职责：无附件正文门槛；使用：作者侧界面；边界：缺省时兼容历史响应。
	PostBodyMinChars *int `json:"postBodyMinChars,omitempty"`
	// PostBodyWithResourceMinChars 职责：有附件正文门槛；使用：作者侧界面；边界：缺省时兼容历史响应。
	PostBodyWithResourceMinChars *int `json:"postBodyWithResourceMinChars,omitempty"`
}

// PostLimits 描述服务端当前生效的发帖/编辑内容与数量上限。
// 职责：向前端和客户端 Go 层传递标题、正文、图片、表情、提及与富文本样式配额。
// 使用：ForumLimits.Post 字段。
// 边界：所有字段为正整数，缺省由客户端回退内置默认值。
type PostLimits struct {
	// MaxEmbeds 职责：限制网页块数量；使用：发帖与改帖；边界：零表示未开放。
	MaxEmbeds int `json:"maxEmbeds"`
	// MaxSurveys 职责：限制收集表数量；使用：发帖与改帖；边界：零表示未开放。
	MaxSurveys int `json:"maxSurveys"`
	// MaxCodexRefs 职责：限制行内图鉴数量；使用：发布与编辑器能力判断；边界：零表示未开放。
	MaxCodexRefs int `json:"maxCodexRefs"`
	// UnlimitedResources 职责：标记主帖附件不限量；使用：按配额校验；边界：仍限制市场引用。
	UnlimitedResources bool `json:"unlimitedResources"`
	// MaxThunderstoreMods 职责：限制保留和新增的市场引用；使用：发布前校验；边界：缺省为 100。
	MaxThunderstoreMods int `json:"maxThunderstoreMods"`
	TitleMaxChars       int `json:"titleMaxChars"`
	BodyMaxChars        int `json:"bodyMaxChars"`
	MaxImages           int `json:"maxImages"`
	MaxEmojis           int `json:"maxEmojis"`
	MaxMentions         int `json:"maxMentions"`
	MaxStyles           int `json:"maxStyles"`
}

// ReplyLimits 描述服务端当前生效的回复内容与数量上限。
// 职责：向前端和客户端 Go 层传递回复正文、图片、表情与提及配额。
// 使用：ForumLimits.Reply 字段。
// 边界：所有字段为正整数，缺省由客户端回退内置默认值。
type ReplyLimits struct {
	// MaxCodexRefs 职责：限制行内图鉴数量；使用：发布与编辑器能力判断；边界：零表示未开放。
	MaxCodexRefs int `json:"maxCodexRefs"`
	// UnlimitedResources 职责：标记回复附件不限量；使用：回复预检；边界：仅限图片和蓝图。
	UnlimitedResources bool `json:"unlimitedResources"`
	BodyMaxChars       int  `json:"bodyMaxChars"`
	MaxImages          int  `json:"maxImages"`
	MaxEmojis          int  `json:"maxEmojis"`
	MaxMentions        int  `json:"maxMentions"`
}

// FileLimits 描述服务端当前生效的各类论坛文件体积上限与账号托管总配额（精确字节数）。
// 职责：统一驱动客户端选图/拖图/选附件提示、本地体积校验与裁剪导出目标上限。
// 使用：ForumLimits.Files 字段。
// 边界：所有字段为正字节数，缺省由客户端回退内置默认值。
type FileLimits struct {
	// UnlimitedSingleFileSize 职责：放开正文文件字节限制；使用：选取与发布；边界：保留格式与像素校验。
	UnlimitedSingleFileSize bool `json:"unlimitedSingleFileSize"`
	// InlineBlueprintCountsQuota 职责：声明内联蓝图占用配额；使用：按 UTF-8 计费；边界：旧服务端默认为否。
	InlineBlueprintCountsQuota bool  `json:"inlineBlueprintCountsQuota"`
	MaxImageBytes              int64 `json:"maxImageBytes"`
	MaxVideoBytes              int64 `json:"maxVideoBytes"`
	MaxBlueprintBytes          int64 `json:"maxBlueprintBytes"`
	MaxModBytes                int64 `json:"maxModBytes"`
	MaxSaveBytes               int64 `json:"maxSaveBytes"`
	MaxCoverBytes              int64 `json:"maxCoverBytes"`
	MaxAuthorBannerBytes       int64 `json:"maxAuthorBannerBytes"`
	QuotaBytes                 int64 `json:"quotaBytes"`
}
