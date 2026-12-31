package forum

// 文件职责：定义论坛用户提及、作者主页、横幅及头衔契约。
// 使用：编辑器检索用户，作者主页与成长中心展示身份和成就。
// 边界：公开资料与本人操作分开，头衔摘要沿用社区公共类型。

import "DysonSphereBox/apiDefinition/community"

// MentionUser 描述帖子或回复正文中被 @ 提及用户的最新公开资料。
// 职责：承载被提及用户的稳定 ID、最新昵称、头像与佩戴头衔。
// 使用：PostDetail.Mentions、MyPostDetail.Mentions 与 Reply.Mentions 渲染 @ 胶囊与跳转作者主页。
// 边界：服务端仅返回当前仍可用的账号，缺省账号由前端回退正文中的规范化昵称快照。
type MentionUser struct {
	// UserID 职责：被提及用户的数字主键；使用：与 [[mention:<id>]] 绑定并跳转作者主页；边界：正整数。
	UserID uint `json:"userId"`
	// NickName 职责：被提及用户当前最新昵称；使用：覆盖历史快照文案；边界：纯文本。
	NickName string `json:"nickName"`
	// Avatar 职责：被提及用户头像地址；使用：辅助展示；边界：未设置时为空串。
	Avatar string `json:"avatar,omitempty"`
	// EquippedTitle 职责：被提及用户当前佩戴头衔；使用：辅助展示；边界：未佩戴时省略。
	EquippedTitle *TitleBadge `json:"equippedTitle,omitempty"`
}

// MentionUserSearchRequest 描述内联 @ 用户昵称检索的客户端入参。
// 职责：携带会话键、非空昵称关键词、可选帖子上下文 ID 与分页信息。
// 使用：ForumService.SearchMentionUsers 调用，驱动编辑器内联 @ 检索器懒加载。
// 边界：Keyword 去首尾空白后必须为 1 到 60 个 Unicode 字符；空关键词不得请求远端。
type MentionUserSearchRequest struct {
	// SessionKey 职责：前端当前账号会话键；使用：本机会话隔离；边界：不透传远端。
	SessionKey string `json:"sessionKey"`
	// Keyword 职责：用户昵称搜索关键词；使用：服务端模糊匹配正常账号昵称；边界：去空白后 1 到 60 字符。
	Keyword string `json:"keyword"`
	// PostID 职责：可选当前帖子 ID；使用：服务端按楼主与本帖参与者优先排序；边界：0 时不传 query。
	PostID uint `json:"postId,omitempty"`
	// Page 职责：页码；使用：内联列表触底懒加载；边界：从 1 开始。
	Page int `json:"page"`
	// PageSize 职责：每页候选人数；使用：控制浮层每次返回量；边界：默认 8，上限 20。
	PageSize int `json:"pageSize"`
}

// MentionUserSearchPage 描述内联 @ 昵称检索的分页结果。
// 职责：映射 GET /client/forum/users/search 的响应结构。
// 使用：编辑器内联检索器懒加载候选列表与触底翻页。
// 边界：List 保证初始化为非 nil 切片。
type MentionUserSearchPage struct {
	// Page 职责：当前页码；使用：翻页状态维护；边界：从 1 开始。
	Page int `json:"page"`
	// PageSize 职责：每页条数；使用：翻页步长；边界：默认 8，最大 20。
	PageSize int `json:"pageSize"`
	// Total 职责：符合关键词的候选用户总数；使用：辅助状态判断；边界：非负整数。
	Total int64 `json:"total"`
	// HasMore 职责：标识是否还有下一页候选；使用：驱动列表触底懒加载；边界：由服务端计算。
	HasMore bool `json:"hasMore"`
	// List 职责：当前页候选用户列表；使用：候选浮层渲染；边界：无命中时为空数组。
	List []MentionUserCandidate `json:"list"`
}

// MentionUserCandidate 描述内联 @ 检索器返回的单个候选社区用户。
// 职责：承载候选人的身份资料以及在当前帖子中的角色标识。
// 使用：MentionUserSearchPage.List 供编辑器内联检索浮层排序与展示。
// 边界：仅包含正常未删除账号的公开信息，不含登录名、邮箱或手机号。
type MentionUserCandidate struct {
	// UserID 职责：候选用户数字主键；使用：写入 [[mention:<id>|...]] 标记；边界：正整数。
	UserID uint `json:"userId"`
	// NickName 职责：候选用户当前昵称；使用：候选列表展示与写入快照；边界：非空纯文本。
	NickName string `json:"nickName"`
	// Avatar 职责：候选用户头像地址；使用：候选列表头像展示；边界：未设置时为空串。
	Avatar string `json:"avatar,omitempty"`
	// EquippedTitle 职责：候选用户当前佩戴头衔；使用：候选行区分同名用户；边界：未佩戴时省略。
	EquippedTitle *TitleBadge `json:"equippedTitle,omitempty"`
	// IsPostAuthor 职责：标识候选人是否为当前帖子楼主；使用：候选行展示「楼主」标签；边界：未传 postId 时恒为 false。
	IsPostAuthor bool `json:"isPostAuthor"`
	// IsParticipant 职责：标识候选人是否参与过当前帖子讨论；使用：候选行展示参与标识与置顶排序；边界：未传 postId 时恒为 false。
	IsParticipant bool `json:"isParticipant"`
}

// AuthorProfileRequest 描述查询作者公开档案的客户端入参。
// 职责：携带会话键与目标作者数字 ID。
// 使用：ForumService.AuthorProfile 调用。
// 边界：AuthorID 必须大于 0。
type AuthorProfileRequest struct {
	// SessionKey 职责：前端当前账号会话键；使用：本机会话隔离；边界：不透传远端。
	SessionKey string `json:"sessionKey"`
	// AuthorID 职责：目标作者数字 ID；使用：替换路径模板中的 {{ID}}；边界：必须为正整数。
	AuthorID uint `json:"authorId"`
	// Force 职责：显式跳过短时缓存；使用：手动刷新作者页；边界：仅客户端使用。
	Force bool `json:"force,omitempty"`
	// SnapshotOnly 职责：回读 Go 快照；使用：轻事件投影；边界：未命中不联网。
	SnapshotOnly bool `json:"snapshotOnly,omitempty"`
}

// AuthorProfile 描述指定作者的公开档案。
// 职责：映射 GET /client/forum/authors/:id 响应。
// 使用：作者首页顶部资料卡与右侧成就卡渲染。
// 边界：不存在或已删除作者由服务端返回 notFound。
type AuthorProfile struct {
	// AuthorID 职责：作者数字用户 ID（对应 AccountUser.ID）；使用：身份核对与帖子查询；边界：正整数。
	AuthorID uint `json:"authorId"`
	// NickName 职责：作者展示昵称；使用：主页标题展示；边界：服务端返回。
	NickName string `json:"nickName"`
	// Avatar 职责：作者头像地址；使用：主页大头像展示；边界：未设置时为空串。
	Avatar string `json:"avatar"`
	// Banner 职责：作者个人主页封面相对路径（含查询版本号）；使用：主页顶部横幅经受控代理展示；边界：未设置时为空串，客户端回退默认渐变。
	Banner string `json:"banner"`
	// JoinedAt 职责：账号创建时间 RFC3339 字符串；使用：加入时间展示；边界：服务端返回。
	JoinedAt string `json:"joinedAt"`
	// Stats 职责：作者公开创作统计；使用：右侧创作成就卡展示；边界：非空结构体。
	Stats AuthorStats `json:"stats"`
	// EquippedTitle 职责：承载当前佩戴的头衔；使用：作者主页署名；边界：未佩戴或旧服务端缺省时省略。
	EquippedTitle *TitleBadge `json:"equippedTitle,omitempty"`
	// Level 职责：承载等级与经验进度；使用：作者主页成长展示；边界：旧服务端缺省时省略。
	Level *AuthorLevelSummary `json:"level,omitempty"`
	// Titles 职责：承载已获得的永久头衔；使用：作者主页成就展示；边界：无条目时允许省略。
	Titles []AuthorTitleItem `json:"titles,omitempty"`
	// CoCreator 职责：承载作者定制资料；使用：作者主页；边界：无展示资格时省略。
	CoCreator *AuthorCoCreator `json:"coCreator,omitempty"`
	// GovernanceTarget 职责：承载访问者可见的治理摘要；使用：作者主页；边界：由服务端裁剪可见性和动作权限。
	GovernanceTarget *AuthorGovernanceTarget `json:"governanceTarget,omitempty"`
}

// AuthorStats 描述作者公开主页的社区创作统计。
// 职责：承载公开帖子数、在公开帖下的公开回复数与公开正文资源数。
// 使用：AuthorProfile.Stats 字段供作者首页成就卡展示。
// 边界：封面与回复附件不计入 ResourceCount。
type AuthorStats struct {
	// LikeCount 职责：传递获赞数；使用：论坛互动视图；边界：缺省取零值。
	LikeCount int64 `json:"likeCount"`
	// PostCount 职责：作者公开帖子总数；使用：作者成就卡展示；边界：非负整数。
	PostCount int64 `json:"postCount"`
	// ReplyCount 职责：作者在公开帖下的公开回复总数；使用：作者成就卡展示；边界：非负整数。
	ReplyCount int64 `json:"replyCount"`
	// ResourceCount 职责：作者公开帖正文可用资源总数（含内联与市场引用）；使用：作者成就卡展示；边界：非负整数。
	ResourceCount int64 `json:"resourceCount"`
}

// UploadMyBannerRequest 描述上传或替换个人主页封面的桌面端入参。
// 职责：携带当前账号会话键、文件名与纯 Base64 编码的图片内容。
// 使用：ForumService.UploadMyBanner 接收裁剪器或选图器提交的图片数据。
// 边界：支持 JPEG/PNG/WebP、体积受当前会话限制、宽高不超过 2560×1024；SessionKey 仅本机校验不透传远端。
type UploadMyBannerRequest struct {
	// SessionKey 职责：前端当前账号会话键；使用：本机会话隔离；边界：不透传远端。
	SessionKey string `json:"sessionKey"`
	// FileName 职责：上传图片展示文件名；使用：构造 multipart 文件名；边界：为空时回退默认文件名。
	FileName string `json:"fileName,omitempty"`
	// ContentBase64 职责：图片原始字节的纯 Base64 文本（不含 data URL 前缀）；使用：Go 侧解码校验后以 banner 字段上传；边界：解码后不超过 MaxAuthorBannerBytes。
	ContentBase64 string `json:"contentBase64"`
}

// AuthorBannerResult 描述上传、替换或移除个人主页封面后的服务端回执。
// 职责：映射 POST/DELETE /client/forum/my/banner 的 data 结构。
// 使用：ForumService.UploadMyBanner 与 DeleteMyBanner 返回给前端同步当前主页横幅。
// 边界：移除或无封面时 Banner 为空字符串；上传成功为带版本参数的根相对路径。
type AuthorBannerResult struct {
	// Banner 职责：更新后的个人主页封面相对路径；使用：触发界面立即刷新横幅；边界：移除封面时为空串。
	Banner string `json:"banner"`
}

// 职责：定义论坛头衔、等级和成就的传输契约。
// 使用：作者署名、公开主页和「我的头衔」中心。
// 边界：头衔归属、佩戴状态与经验由服务端判定。

// TitleBadge 描述作者当前佩戴的头衔。
// 职责：承载署名胶囊所需的摘要字段。
// 使用：帖子、回复、作者主页与成长中心展示。
// 边界：由服务端返回当前生效的头衔。
type TitleBadge = community.TitleBadge

// TitleStylesheet 描述服务端聚合编译的头衔自定义样式表。
// 职责：封装样式表内容及其版本。
// 使用：论坛界面读取版本并更新头衔样式。
// 边界：版本和样式内容均由服务端生成。
type TitleStylesheet struct {
	// Version 职责：标识样式表内容的版本；使用：判断是否需要替换样式；边界：按服务端返回的字符串比较。
	Version string `json:"version"`
	// CSS 职责：承载聚合编译后的头衔样式；使用：论坛界面应用样式；边界：允许空字符串表示没有自定义样式。
	CSS string `json:"css"`
}

// AuthorLevelSummary 描述作者的等级与经验进度。
// 职责：承载等级、累计经验和升级门槛。
// 使用：作者主页和成长中心的等级进度展示。
// 边界：达到最高等级时按 IsMax 判断展示方式。
type AuthorLevelSummary struct {
	// Level 职责：标识社区等级；使用：等级展示；边界：由服务端计算。
	Level int `json:"level"`
	// Exp 职责：保存当前累计经验；使用：成长进度；边界：非负整数。
	Exp int64 `json:"exp"`
	// CurrentLevelExp 职责：保存当前等级的经验门槛；使用：进度区间起点；边界：采用累计经验。
	CurrentLevelExp int64 `json:"currentLevelExp"`
	// NextLevelExp 职责：保存下一等级的经验门槛；使用：进度区间终点；边界：满级时以 IsMax 为准。
	NextLevelExp int64 `json:"nextLevelExp"`
	// TitleCode 职责：标识当前等级对应的头衔；使用：关联等级头衔条目；边界：当前佩戴的头衔可与此不同。
	TitleCode string `json:"titleCode"`
	// TitleName 职责：保存当前等级头衔的名称；使用：等级信息展示；边界：由服务端返回。
	TitleName string `json:"titleName"`
	// IsMax 职责：标识是否达到最高等级；使用：满级提示；边界：为真时无需计算升级进度。
	IsMax bool `json:"isMax"`
}

// AuthorTitleItem 描述作者已获得的永久头衔。
// 职责：承载公开头衔的身份、展示信息与获得时间。
// 使用：作者公开主页展示已获得成就。
// 边界：只包含服务端允许公开的条目。
type AuthorTitleItem struct {
	// Code 职责：标识头衔；使用：列表键与头衔关联；边界：由服务端分配。
	Code string `json:"code"`
	// Name 职责：保存头衔名称；使用：条目标题；边界：纯文本。
	Name string `json:"name"`
	// Category 职责：标识头衔类别；使用：类别展示；边界：沿用 TitleBadge.Category 契约。
	Category string `json:"category"`
	// Style 职责：指定头衔样式；使用：胶囊样式映射；边界：沿用 TitleBadge.Style 契约。
	Style string `json:"style"`
	// Icon 职责：透传内置图标标识；使用：作者主页展示头衔图标；边界：沿用 TitleBadge.Icon 契约，空值省略。
	Icon string `json:"icon,omitempty"`
	// Description 职责：保存头衔说明；使用：成就详情展示；边界：纯文本。
	Description string `json:"description"`
	// GrantedAt 职责：记录头衔授予时间；使用：获得时间展示；边界：采用服务端返回的时间字符串。
	GrantedAt string `json:"grantedAt"`
	// CoverImage 职责：透传头衔封面图片地址；使用：作者主页展示头衔封面；边界：沿用 TitleBadge.CoverImage 契约，空值省略。
	CoverImage string `json:"coverImage,omitempty"`
	// OrnamentImage 职责：透传头衔装饰图片地址；使用：作者主页展示头衔装饰；边界：沿用 TitleBadge.OrnamentImage 契约，空值省略。
	OrnamentImage string `json:"ornamentImage,omitempty"`
	// OrnamentPosition 职责：透传装饰图片位置；使用：作者主页布置头衔装饰；边界：沿用 TitleBadge.OrnamentPosition 契约，空值省略。
	OrnamentPosition string `json:"ornamentPosition,omitempty"`
}

// ExpRuleItem 描述一条社区经验获取规则。
// 职责：承载获得经验的条件、数值与限制说明。
// 使用：成长中心的经验规则展示。
// 边界：实际发放由服务端处理。
type ExpRuleItem struct {
	// Key 职责：标识经验规则；使用：列表键；边界：由服务端分配。
	Key string `json:"key"`
	// Label 职责：保存规则名称；使用：规则标题展示；边界：纯文本。
	Label string `json:"label"`
	// Exp 职责：保存经验数值；使用：规则奖励展示；边界：由服务端配置。
	Exp int64 `json:"exp"`
	// Note 职责：保存规则补充说明；使用：展示触发条件或限制；边界：纯文本。
	Note string `json:"note"`
}

// MyTitleItem 描述成长中心中的一个头衔条目。
// 职责：承载头衔目录、获得状态、佩戴状态和解锁进度。
// 使用：「我的头衔」中心展示条目并决定佩戴入口。
// 边界：是否能够佩戴由服务端验证。
type MyTitleItem struct {
	// Code 职责：标识头衔；使用：列表键和佩戴请求；边界：由服务端分配。
	Code string `json:"code"`
	// Name 职责：保存头衔名称；使用：条目标题；边界：纯文本。
	Name string `json:"name"`
	// Category 职责：标识头衔类别；使用：目录分类；边界：沿用 TitleBadge.Category 契约。
	Category string `json:"category"`
	// Style 职责：指定头衔样式；使用：头衔胶囊样式映射；边界：沿用 TitleBadge.Style 契约。
	Style string `json:"style"`
	// Icon 职责：透传内置图标标识；使用：成长中心展示头衔图标；边界：沿用 TitleBadge.Icon 契约，空值省略。
	Icon string `json:"icon,omitempty"`
	// Description 职责：保存头衔说明；使用：展示头衔来源及解锁条件；边界：纯文本。
	Description string `json:"description"`
	// CoverImage 职责：透传头衔封面图片地址；使用：成长中心展示头衔封面；边界：沿用 TitleBadge.CoverImage 契约，空值省略。
	CoverImage string `json:"coverImage,omitempty"`
	// OrnamentImage 职责：透传头衔装饰图片地址；使用：成长中心展示头衔装饰；边界：沿用 TitleBadge.OrnamentImage 契约，空值省略。
	OrnamentImage string `json:"ornamentImage,omitempty"`
	// OrnamentPosition 职责：透传装饰图片位置；使用：成长中心布置头衔装饰；边界：沿用 TitleBadge.OrnamentPosition 契约，空值省略。
	OrnamentPosition string `json:"ornamentPosition,omitempty"`
	// Unlocked 职责：标识头衔是否解锁；使用：展示已获得状态和佩戴入口；边界：以服务端状态为准。
	Unlocked bool `json:"unlocked"`
	// Equipped 职责：标识头衔当前是否生效；使用：展示佩戴状态；边界：自动佩戴同样可以为真。
	Equipped bool `json:"equipped"`
	// GrantedAt 职责：记录头衔授予时间；使用：获得时间展示；边界：无授予记录时省略。
	GrantedAt string `json:"grantedAt,omitempty"`
	// ProgressCurrent 职责：保存当前解锁进度；使用：展示累计值；边界：由服务端计算。
	ProgressCurrent int64 `json:"progressCurrent"`
	// ProgressTarget 职责：保存解锁门槛；使用：页内进度展示；边界：由服务端配置。
	ProgressTarget int64 `json:"progressTarget"`
	// ProgressUnit 职责：保存进度单位；使用：标注进度含义；边界：无单位时省略。
	ProgressUnit string `json:"progressUnit,omitempty"`
	// Sort 职责：保存目录顺序权重；使用：头衔条目排序；边界：由服务端维护。
	Sort int `json:"sort"`
}

// MyTitleCenter 描述当前账号的完整头衔与成长中心。
// 职责：汇总佩戴模式、生效头衔、等级、经验规则与头衔目录。
// 使用：初次进入成长中心与切换佩戴后的状态同步。
// 边界：仅返回当前已验证账号的数据。
type MyTitleCenter struct {
	// EquipMode 职责：标识头衔佩戴模式；使用：显示自动或手动选择状态；边界：契约值为 auto 或 manual。
	EquipMode string `json:"equipMode"`
	// EquippedTitleCode 职责：标识当前生效头衔；使用：在目录中定位佩戴项；边界：无生效头衔时为空串。
	EquippedTitleCode string `json:"equippedTitleCode"`
	// EquippedTitle 职责：承载当前生效头衔；使用：署名预览；边界：无可展示的头衔时省略。
	EquippedTitle *TitleBadge `json:"equippedTitle,omitempty"`
	// Level 职责：承载当前账号等级与经验；使用：成长进度展示；边界：由服务端计算。
	Level AuthorLevelSummary `json:"level"`
	// ExpRules 职责：承载经验获取规则；使用：规则列表展示；边界：成功返回时无规则用空数组表示。
	ExpRules []ExpRuleItem `json:"expRules"`
	// Items 职责：承载头衔目录及解锁进度；使用：头衔列表展示；边界：成功返回时无条目用空数组表示。
	Items []MyTitleItem `json:"items"`
}

// EquipMyTitleRequest 描述佩戴头衔的桌面端入参。
// 职责：携带当前会话键与目标头衔编码。
// 使用：ForumService.EquipMyTitle 接收佩戴或恢复自动操作。
// 边界：会话键仅供本机校验，远端请求只发送头衔编码。
type EquipMyTitleRequest struct {
	// SessionKey 职责：标识当前账号会话；使用：本机会话核验；边界：不透传远端。
	SessionKey string `json:"sessionKey"`
	// TitleCode 职责：标识目标头衔；使用：佩戴已解锁的头衔；边界：空串恢复自动跟随最高等级头衔。
	TitleCode string `json:"titleCode"`
}
