package forum

// 文件职责：定义论坛本地草稿的摘要、详情与读写参数。
// 使用：草稿箱按账号列出、恢复、保存或删除本机草稿。
// 边界：仅承载客户端与编辑器间的数据，不定义持久化模型或远端提交格式。

// LocalDraftSummary 描述客户端 SQLite 本地草稿箱中的单条摘要。
// 职责：向「我的帖子 -> 草稿箱」提供标题、摘要、封面缩略与保存时间。
// 使用：ForumService.ListLocalDrafts 与 SaveLocalDraft 返回。
// 边界：按账号与服务器隔离，仅存于本机数据库。
type LocalDraftSummary struct {
	// ID 职责：本地草稿主键；使用：加载与删除草稿；边界：正整数。
	ID uint64 `json:"id"`
	// CategoryID 职责：草稿所选分类 ID；使用：分类名称映射；边界：未选时为 0。
	CategoryID uint `json:"categoryId"`
	// Title 职责：草稿标题；使用：草稿列表展示；边界：可为空，前端回退「未命名草稿」。
	Title string `json:"title"`
	// Excerpt 职责：草稿正文纯文本摘要；使用：列表辅助预览；边界：最多 160 字符。
	Excerpt string `json:"excerpt"`
	// HasCover 职责：草稿是否已选封面；使用：辅助标识；边界：不回传完整 Base64 以减小列表负载。
	HasCover bool `json:"hasCover"`
	// ResourceSummary 职责：已绑资源简短文案（如「2 张图片、1 份蓝图」）；使用：列表辅助展示；边界：可为空。
	ResourceSummary string `json:"resourceSummary"`
	// UpdatedAt 职责：最近保存时间 RFC3339；使用：倒序展示；边界：本机时间。
	UpdatedAt string `json:"updatedAt"`
}

// LocalDraftDetail 描述本地草稿完整内容，供恢复到发帖编辑器使用。
// 职责：承载标题、正文、封面与前端绑定的 JSON 序列化快照。
// 使用：ForumService.GetLocalDraft 返回。
// 边界：已绑本地图片/视频在读取时由后端重新校验并注册本地预览令牌；已缺失文件自动忽略并在 MissingFiles 告知。
type LocalDraftDetail struct {
	// CoverPreset 职责：传递官方封面标识；使用：按主题取图；边界：不与独立封面并存。
	CoverPreset string `json:"coverPreset,omitempty"`
	// AutoBlueprintCoverTheme 职责：保存自动工程图的图纸主题；使用：恢复草稿；边界：历史草稿默认深色。
	AutoBlueprintCoverTheme string `json:"autoBlueprintCoverTheme,omitempty"`
	// ID 职责：本地草稿主键；使用：继续保存时原地更新；边界：正整数。
	ID uint64 `json:"id"`
	// CategoryID 职责：草稿所选分类 ID；使用：回填分类；边界：0 表示未选。
	CategoryID uint `json:"categoryId"`
	// Title 职责：草稿标题；使用：回填标题输入框；边界：纯文本。
	Title string `json:"title"`
	// Body 职责：草稿 Markdown 正文；使用：回填编辑器；边界：纯文本。
	Body string `json:"body"`
	// CoverJPEG 职责：已裁剪封面 JPEG Base64；使用：回填封面预览；边界：无封面为空串。
	CoverJPEG string `json:"coverJpeg,omitempty"`
	// BindingsJSON 职责：恢复受控本地预览后的资源绑定 JSON；使用：前端还原 DraftBindings；边界：合法 JSON 对象文本。
	BindingsJSON string `json:"bindingsJson"`
	// MissingFiles 职责：读取草稿时本机已不存在或失效的文件名提示列表；使用：友好提醒用户重新选择；边界：全部存在时为空切片。
	MissingFiles []string `json:"missingFiles"`
	// UpdatedAt 职责：最近保存时间 RFC3339；使用：状态提示；边界：本机时间。
	UpdatedAt string `json:"updatedAt"`
}

// SaveLocalDraftRequest 描述保存或更新本地草稿的请求入参。
// 职责：把当前发帖编辑器中的标题、正文、封面与资源绑定快照写入本地 SQLite。
// 使用：ForumService.SaveLocalDraft 调用。
// 边界：ID 为 0 时新建，大于 0 时仅更新当前账号作用域内的对应草稿。
type SaveLocalDraftRequest struct {
	// CoverPreset 职责：传递官方封面标识；使用：按主题取图；边界：不与独立封面并存。
	CoverPreset string `json:"coverPreset,omitempty"`
	// AutoBlueprintCoverTheme 职责：保存自动工程图的图纸主题；使用：恢复草稿；边界：历史草稿默认深色。
	AutoBlueprintCoverTheme string `json:"autoBlueprintCoverTheme,omitempty"`
	// SessionKey 职责：前端当前账号会话键；使用：核对并隔离本机草稿作用域；边界：不透传远端。
	SessionKey string `json:"sessionKey"`
	// ID 职责：已有本地草稿 ID；使用：0 为新建，正整数为更新；边界：非负整数。
	ID uint64 `json:"id"`
	// CategoryID 职责：所选分类 ID；使用：保存草稿分类；边界：允许为 0。
	CategoryID uint `json:"categoryId"`
	// Title 职责：草稿标题；使用：持久化；边界：不超过 120 字符。
	Title string `json:"title"`
	// Body 职责：草稿正文；使用：持久化；边界：不超过 10,000 字符。
	Body string `json:"body"`
	// CoverJPEG 职责：封面 JPEG Base64；使用：持久化；边界：可选，体积不超过 MaxCoverBytes。
	CoverJPEG string `json:"coverJpeg,omitempty"`
	// BindingsJSON 职责：前端资源绑定 JSON 字符串；使用：保存本地文件路径及内联/市场引用；边界：不保存二进制文件内容。
	BindingsJSON string `json:"bindingsJson"`
	// ResourceSummary 职责：前端生成的已绑资源简短文案；使用：草稿列表展示；边界：可为空。
	ResourceSummary string `json:"resourceSummary"`
}

// LocalDraftIDRequest 描述按主键读取或删除本地草稿的请求入参。
// 职责：绑定会话键与本地草稿 ID。
// 使用：ForumService.GetLocalDraft 与 DeleteLocalDraft 调用。
// 边界：ID 必须大于 0。
type LocalDraftIDRequest struct {
	// SessionKey 职责：前端当前账号会话键；使用：作用域隔离校验；边界：不透传远端。
	SessionKey string `json:"sessionKey"`
	// ID 职责：目标本地草稿主键；使用：定位记录；边界：必须为正整数。
	ID uint64 `json:"id"`
}
