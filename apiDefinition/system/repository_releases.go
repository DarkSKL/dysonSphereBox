package system

// 文件职责：定义仓库发布列表相对路径和 GitHub 响应结构。
// 使用：应用更新源构造查询并解码 GitHub Release 与资产。
// 边界：不处理鉴权、分页决策、缺省 ID 或下载。

import "time"

// RepositoryReleasesPath 职责：描述仓库发布列表地址；使用：交给 ResolveAPIPath；边界：仅包含相对路径。
const RepositoryReleasesPath = "/repos/{{Owner}}/{{Repo}}/releases"

// RepositoryReleasePathParams 职责：提供路径占位参数；使用：发布列表请求；边界：查询参数独立组装。
type RepositoryReleasePathParams struct {
	// Owner 职责：标识仓库所有者；使用：展开 Owner 占位符；边界：由路径解析器转义。
	Owner string
	// Repo 职责：标识仓库名称；使用：展开 Repo 占位符；边界：不含所有者前缀。
	Repo string
}

// GitHubReleaseResponse 职责：保存单条 GitHub 发布记录；使用：发布列表解码；边界：保留远端原始数据。
type GitHubReleaseResponse struct {
	// ID 职责：标识发布记录；使用：更新确认关联；边界：缺失时为零。
	ID int64 `json:"id"`
	// TagName 职责：提供发布标签；使用：更新库解析版本；边界：保留原始前缀。
	TagName string `json:"tag_name"`
	// Prerelease 职责：标识预发布；使用：更新库过滤；边界：只反映远端状态。
	Prerelease bool `json:"prerelease"`
	// Draft 职责：标识草稿；使用：更新库过滤；边界：只反映远端状态。
	Draft bool `json:"draft"`
	// Name 职责：提供发布标题；使用：更新提示展示；边界：可能为空。
	Name string `json:"name"`
	// Body 职责：提供发布说明；使用：更新提示展示；边界：保留原文。
	Body string `json:"body"`
	// HTMLURL 职责：提供发布页面；使用：前端打开详情；边界：可能为空。
	HTMLURL string `json:"html_url"`
	// URL 职责：提供 API 资源地址；使用：页面地址缺失时兜底；边界：可能不是浏览器页面。
	URL string `json:"url"`
	// CreatedAt 职责：提供创建时间；使用：没有发布时间时展示；边界：缺失时为零值。
	CreatedAt time.Time `json:"created_at"`
	// PublishedAt 职责：提供发布时间；使用：更新提示展示；边界：缺失时为零值。
	PublishedAt time.Time `json:"published_at"`
	// Assets 职责：承载附件列表；使用：平台匹配和下载；边界：保留完整列表。
	Assets []GitHubReleaseAssetResponse `json:"assets"`
}

// GitHubReleaseAssetResponse 职责：保存 GitHub 附件元数据；使用：发布解析和下载；边界：不携带凭据。
type GitHubReleaseAssetResponse struct {
	// ID 职责：标识附件；使用：缓存关联；边界：缺失时为零。
	ID int64 `json:"id"`
	// Name 职责：提供附件文件名；使用：平台和校验文件匹配；边界：保留远端原值。
	Name string `json:"name"`
	// Size 职责：提供声明的字节数；使用：进度回退值；边界：实际响应长度优先。
	Size int `json:"size"`
	// BrowserDownloadURL 职责：提供公开下载地址；使用：匿名直连；边界：不经过资产 API。
	BrowserDownloadURL string `json:"browser_download_url"`
	// URL 职责：提供附件 API 地址；使用：认证下载；边界：可能重定向到文件托管站点。
	URL string `json:"url"`
}
