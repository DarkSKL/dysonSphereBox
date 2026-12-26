package forum

// 文件职责：声明论坛资源的展示、读取、导入及上传槽位。
// 使用：帖子与回复通过槽位关联媒体、蓝图和模组，编辑器可选择或拖入本地文件。
// 边界：远端资源描述与本地暂存输入分开，保留旧版单槽引用。

// Resource 描述可见帖、作者私有帖或可见回复携带的单个资源元数据。
// 职责：承载蓝图、模组、存档、图片或视频的展示与获取信息。
// 使用：渲染资源卡、媒体播放器、编辑回填及触发复制、下载、导入或打开市场。
// 边界：下架资源不会出现在列表中，只通过 BodyBlock.State 体现。
type Resource struct {
	// ID 职责：资源正整数 ID；使用：媒体读取、下载、编辑保留与举报；边界：正整数。
	ID uint `json:"id"`
	// Type 职责：资源类型（blueprint/save/mod/image/video）；使用：分发渲染组件与导入逻辑；边界：契约枚举。
	Type string `json:"type"`
	// Source 职责：资源来源（upload/inline/thunderstore）；使用：决定获取方式；边界：契约枚举。
	Source string `json:"source"`
	// Name 职责：资源展示名或原始文件名；使用：卡片展示及导入落盘名；边界：导入前需做安全文件名清理。
	Name string `json:"name"`
	// BlueprintCode 职责：内联蓝图编码；使用：inline 蓝图直接复制或导入；边界：托管文件为空。
	BlueprintCode string `json:"blueprintCode,omitempty"`
	// Size 职责：托管文件字节数；使用：展示体积及下载校验；边界：市场引用不占空间。
	Size int64 `json:"size,omitempty"`
	// SHA256 职责：托管文件小写十六进制 SHA-256；使用：下载后完整性校验；边界：托管文件非空。
	SHA256 string `json:"sha256,omitempty"`
	// Namespace 职责：Thunderstore 包命名空间；使用：市场定位；边界：仅 thunderstore 来源。
	Namespace string `json:"namespace,omitempty"`
	// PackageName 职责：Thunderstore 包名；使用：市场定位；边界：仅 thunderstore 来源。
	PackageName string `json:"packageName,omitempty"`
	// Version 职责：Thunderstore 指定版本号；使用：存在时按版本定位；边界：普通包页可为空。
	Version string `json:"version,omitempty"`
	// URL 职责：规范化 Thunderstore 链接；使用：展示与外链参考；边界：仅 thunderstore 来源。
	URL string `json:"url,omitempty"`
	// ContentType 职责：图片或视频真实 MIME 类型；使用：媒体展示辅助；边界：仅媒体资源。
	ContentType string `json:"contentType,omitempty"`
}

// ResourceActionRequest 描述针对单个论坛资源的读取或导入请求。
// 职责：在获取或导入前按当前会话重新向服务端核对资源可用性。
// 使用：GetResource、FetchBlueprintCode、ImportBlueprint、ImportSave、ImportMod 调用。
// 边界：ResourceID 必须为正整数。
type ResourceActionRequest struct {
	// SessionKey 职责：前端当前账号会话键；使用：本机会话守卫；边界：不发送到服务端。
	SessionKey string `json:"sessionKey"`
	// ResourceID 职责：目标资源 ID；使用：复核可用性与下载；边界：必须为正整数。
	ResourceID uint `json:"resourceId"`
}

// BlueprintCodeResult 描述提取出的蓝图名称和编码。
// 职责：供前端复制内联或托管 .txt 蓝图编码到剪贴板。
// 使用：ForumService.FetchBlueprintCode 返回。
// 边界：托管文件已经过长度、SHA-256 与 UTF-8 校验。
type BlueprintCodeResult struct {
	// Name 职责：蓝图展示名；使用：提示文案；边界：非空。
	Name string `json:"name"`
	// BlueprintCode 职责：蓝图编码正文；使用：写入剪贴板；边界：UTF-8 文本。
	BlueprintCode string `json:"blueprintCode"`
}

// ResourceImportResult 描述蓝图、存档或模组导入本地环境的结果。
// 职责：向前端反馈导入成功提示或资源信息。
// 使用：ImportBlueprint、ImportSave、ImportMod 返回。
// 边界：冲突或校验失败通过错误返回并保留原本地文件。
type ResourceImportResult struct {
	// Message 职责：用户可读的结果说明；使用：界面提示；边界：非空中文消息。
	Message string `json:"message"`
	// Name 职责：导入的资源展示名；使用：界面反馈；边界：来自服务端资源名。
	Name string `json:"name"`
	// Type 职责：资源类型（blueprint/save/mod）；使用：前端区分后续跳转；边界：契约枚举。
	Type string `json:"type"`
	// Source 职责：资源来源；使用：诊断与提示；边界：契约枚举。
	Source string `json:"source"`
}

// PublishBlueprintInput 描述发帖、编辑或回复时以内联编码提交的蓝图信息。
// 职责：对应 post 或 reply JSON 中可选的 blueprint 字段。
// 使用：用户选择以蓝图编码方式插入蓝图时传入。
// 边界：与 BlueprintFilePath 互斥。
type PublishBlueprintInput struct {
	// Name 职责：蓝图展示名称；使用：资源卡与导入命名；边界：去除两端空白后为 1 至 120 个字符。
	Name string `json:"name"`
	// BlueprintCode 职责：蓝图编码文本；使用：服务端校验与保存；边界：非空 UTF-8 文本，不含 NUL，大小受当前会话限制。
	BlueprintCode string `json:"blueprintCode"`
}

// PublishBlueprintSlot 职责：提供按槽位绑定的资源元数据；使用：提交多个引用；边界：不携带本机路径。
type PublishBlueprintSlot struct {
	// Slot 职责：标识正文中的资源；使用：关联编号槽或旧单槽；边界：不得与文件重名。
	Slot string `json:"slot"`
	// Name 职责：蓝图展示名称；使用：资源卡与导入命名；边界：去除两端空白后为 1 至 120 个字符。
	Name string `json:"name"`
	// BlueprintCode 职责：蓝图编码文本；使用：服务端校验与保存；边界：非空 UTF-8 文本，不含 NUL，大小受当前会话限制。
	BlueprintCode string `json:"blueprintCode"`
}

// PublishModInput 描述发帖或编辑时以 Thunderstore 市场引用提交的模组信息。
// 职责：对应 post JSON 中可选的 mod 字段。
// 使用：从市场选择或填写 Thunderstore 链接时传入。
// 边界：与 ModFilePath 互斥；传 URL 时不应同时传 Namespace/PackageName。
type PublishModInput struct {
	// Namespace 职责：Thunderstore 命名空间；使用：坐标提交；边界：与 URL 互斥。
	Namespace string `json:"namespace,omitempty"`
	// PackageName 职责：Thunderstore 包名；使用：坐标提交；边界：与 URL 互斥。
	PackageName string `json:"packageName,omitempty"`
	// URL 职责：Thunderstore 包页、版本页或官方下载链接；使用：链接提交；边界：必须为 thunderstore.io HTTPS 链接。
	URL string `json:"url,omitempty"`
	// Version 职责：可选指定版本号；使用：指定版本定位；边界：需满足 x.y.z 语义版本。
	Version string `json:"version,omitempty"`
}

// PublishModSlot 职责：提供按槽位绑定的资源元数据；使用：提交多个引用；边界：不携带本机路径。
type PublishModSlot struct {
	// Slot 职责：标识正文中的资源；使用：关联编号槽或旧单槽；边界：不得与文件重名。
	Slot string `json:"slot"`
	// Namespace 职责：Thunderstore 命名空间；使用：坐标提交；边界：与 URL 互斥。
	Namespace string `json:"namespace,omitempty"`
	// PackageName 职责：Thunderstore 包名；使用：坐标提交；边界：与 URL 互斥。
	PackageName string `json:"packageName,omitempty"`
	// URL 职责：Thunderstore 包页、版本页或官方下载链接；使用：链接提交；边界：必须为 thunderstore.io HTTPS 链接。
	URL string `json:"url,omitempty"`
	// Version 职责：可选指定版本号；使用：指定版本定位；边界：需满足 x.y.z 语义版本。
	Version string `json:"version,omitempty"`
}

// PublishMediaSlot 描述发帖、编辑或回复中绑定的单个本地媒体文件槽位。
// 职责：把正文标签键（如 image1、video）映射到本机文件路径。
// 使用：PublishPostRequest.Media、UpdatePostRequest.Media 与 PublishReplyRequest.Images 传入。
// 边界：Go 侧按槽位名写入 multipart 字段并从磁盘流式读取。
type PublishMediaSlot struct {
	// Slot 职责：multipart 字段名及正文标签键（五类编号槽或兼容单槽）；使用：绑定正文标签；边界：不可重复。
	Slot string `json:"slot"`
	// Path 职责：用户通过本机对话框选择的绝对文件路径；使用：Go 侧流式读取上传；边界：需存在且符合大小与格式限制。
	Path string `json:"path"`
}

// SelectedLocalFile 描述用户通过系统对话框选中的单个待上传本地文件。
// 职责：向编辑器返回展示所需的元数据与受控本地预览地址。
// 使用：SelectImages、SelectVideo、SelectResourceFile 及本地草稿恢复预览时返回给编辑器。
// 边界：不包含文件内容字节，避免大文件跨 IPC 复制。
type SelectedLocalFile struct {
	// Path 职责：本地文件绝对路径；使用：发帖或编辑时传回 Go 流式上传；边界：仅在桌面端本机使用。
	Path string `json:"path"`
	// Name 职责：文件基名；使用：编辑器展示；边界：非空。
	Name string `json:"name"`
	// Size 职责：文件字节数；使用：展示体积；边界：已通过类型上限校验。
	Size int64 `json:"size"`
	// Ext 职责：小写扩展名（含点号）；使用：界面展示；边界：如 .png、.mp4、.dsv。
	Ext string `json:"ext"`
	// ContentType 职责：识别到的 MIME 类型；使用：预览与辅助展示；边界：图片和视频非空。
	ContentType string `json:"contentType"`
	// PreviewURL 职责：仅图片和视频具备的受控本地预览相对 URL；使用：编辑实时预览；边界：需通过 ReleaseLocalPreviews 释放。
	PreviewURL string `json:"previewUrl,omitempty"`
	// PreviewToken 职责：本地预览令牌；使用：释放预览句柄；边界：无预览时为空。
	PreviewToken string `json:"previewToken,omitempty"`
}

// MediaSelectionResult 描述系统文件选择对话框或拖入图片校验的返回结果。
// 职责：统一表达取消选择或成功选中一个或多个文件。
// 使用：编辑器插入图片、视频、蓝图、模组或存档时读取。
// 边界：用户取消时 Canceled 为 true 且 Files 为空数组。
type MediaSelectionResult struct {
	// Files 职责：通过校验的本地文件列表；使用：绑定到编辑器槽位；边界：取消时为空数组。
	Files []SelectedLocalFile `json:"files"`
	// Canceled 职责：用户是否取消了对话框；使用：前端区分取消与失败；边界：无文件选中时为 true。
	Canceled bool `json:"canceled"`
}

// DroppedImageFileInput 描述前端在无法直接解析磁盘路径时提交的单张拖入图片数据。
// 职责：向后端传递拖入图片的原始文件名与 Base64 编码二进制内容。
// 使用：ForumService.StageDroppedImages 在回退路径中暂存并校验图片时接收。
// 边界：单张原始体积受当前单图上限与图片格式魔数双重校验。
type DroppedImageFileInput struct {
	// Name 职责：拖入图片的原始文件名；使用：暂存落盘命名与编辑器展示；边界：经安全文件名清洗。
	Name string `json:"name"`
	// ContentBase64 职责：图片二进制内容的标准 Base64 编码；使用：后端解码并落盘校验；边界：以解码后的字节数计量。
	ContentBase64 string `json:"contentBase64"`
}

// StageDroppedImagesRequest 描述无法解析磁盘路径时批量暂存拖入图片的入参。
// 职责：限定本次最多接收的图片张数并承载拖入图片内容列表。
// 使用：ForumService.StageDroppedImages 接收。
// 边界：MaxCount 限制在 1..32 之间，Files 数量不得超过 MaxCount。
type StageDroppedImagesRequest struct {
	// Files 职责：待暂存并校验的图片列表；使用：逐张解码写盘并注册本地预览；边界：非空且不超过 MaxCount。
	Files []DroppedImageFileInput `json:"files"`
	// MaxCount 职责：当前编辑器允许继续插入的图片上限；使用：后端复核张数；边界：1..32，缺省按 32 处理。
	MaxCount int `json:"maxCount"`
}
