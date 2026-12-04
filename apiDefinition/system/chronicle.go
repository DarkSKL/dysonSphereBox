package system

// 文件职责：声明 Gitee 仓库「星纪」主分支提交与标签接口路径模板和原始响应契约。
// 使用：helper/system/chronicle 通过 utils.ResolveAPIPath 拼接 Gitee Open API v5 地址并解码响应。
// 边界：只定义远端路径常量与原始响应 DTO，不执行 HTTP 请求、不处理本地缓存或错误策略。

import "time"

// Gitee 星纪接口常量集中描述主分支同步使用的远端仓库与 API 模板。
// 职责：统一维护 Gitee API 根路径、默认仓库与相对路径模板，避免在 helper 中散落硬编码。
// 使用：helper/system/chronicle 构造请求地址时引用。
// 边界：不保存访问令牌，不经过私有应用服务器客户端。
const (
	// GiteeAPIBaseURL 是 Gitee Open API v5 基础地址。
	GiteeAPIBaseURL = "https://gitee.com/api/v5"
	// ChronicleDefaultOwner 是戴森球盒子 Gitee 仓库命名空间。
	ChronicleDefaultOwner = "Dark-Skl"
	// ChronicleDefaultRepo 是戴森球盒子 Gitee 仓库名称。
	ChronicleDefaultRepo = "dyson-sphere-box"
	// ChronicleDefaultBranch 是星纪读取的主分支名称。
	ChronicleDefaultBranch = "master"
	// GiteeRepoCommitsPath 是 Gitee 仓库提交列表接口模板。
	GiteeRepoCommitsPath = "/repos/{{Owner}}/{{Repo}}/commits"
	// GiteeRepoTagsPath 是 Gitee 仓库标签列表接口模板。
	GiteeRepoTagsPath = "/repos/{{Owner}}/{{Repo}}/tags"
	// GiteeRepoContributorsPath 是 Gitee 仓库贡献者统计接口模板。
	GiteeRepoContributorsPath = "/repos/{{Owner}}/{{Repo}}/contributors"
	// GiteeUserProfilePath 是 Gitee 用户公开资料接口模板。
	GiteeUserProfilePath = "/users/{{Login}}"
)

// GiteeRepoPathParams 用于解析 Gitee 仓库路径模板中的占位符。
// 职责：向 utils.ResolveAPIPath 提供 Owner 与 Repo 导出字段。
// 使用：helper/system/chronicle 构造 commits、tags 与 contributors URL 时传入。
// 边界：只承载路径占位符参数，不包含查询参数。
type GiteeRepoPathParams struct {
	Owner string
	Repo  string
}

// GiteeUserPathParams 用于解析 Gitee 用户公开资料路径模板中的占位符。
// 职责：向 utils.ResolveAPIPath 提供 Login 导出字段。
// 使用：helper/system/chronicle 补全自动发现贡献者的简介与头像时传入。
// 边界：只承载用户名占位符，不包含鉴权参数。
type GiteeUserPathParams struct {
	Login string
}

// GiteeCommitSignature 描述 Gitee 提交中的作者或提交者签名信息。
// 职责：承接 commit.author 字段中的姓名、邮箱与提交时间。
// 使用：由 GiteeCommitDetail 嵌套解码。
// 边界：时间字段保持原始 RFC3339 文本，由 helper 统一解析日期。
type GiteeCommitSignature struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Date  string `json:"date"`
}

// GiteeCommitDetail 描述 Gitee 提交对象内部的原始 git commit 元数据。
// 职责：承接作者签名与完整提交信息。
// 使用：由 GiteeCommitResponse 嵌套解码。
// 边界：不拆分标题和正文，由转换逻辑处理。
type GiteeCommitDetail struct {
	Author    GiteeCommitSignature `json:"author"`
	Committer GiteeCommitSignature `json:"committer"`
	Message   string               `json:"message"`
}

// GiteeUserBrief 描述 Gitee 接口关联的平台账号简要资料。
// 职责：承接作者 Gitee 登录名、显示名、头像与主页链接。
// 使用：由 GiteeCommitResponse 嵌套解码。
// 边界：未绑定 Gitee 账号的历史提交该字段可能为 nil。
type GiteeUserBrief struct {
	Login     string `json:"login"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
	HTMLURL   string `json:"html_url"`
}

// GiteeUserProfileResponse 描述 Gitee Open API v5 用户公开资料响应。
// 职责：补全自动识别贡献者的公开简介、显示名、头像与主页地址。
// 使用：helper/system/chronicle 在发现新 Gitee 账号或资料缺失时调用 `/users/{login}` 解码。
// 边界：仅读取公开展示字段，请求失败时允许安全降级为空。
type GiteeUserProfileResponse struct {
	Login     string `json:"login"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
	HTMLURL   string `json:"html_url"`
	Bio       string `json:"bio"`
}

// GiteeContributorResponse 描述 Gitee Open API v5 仓库贡献者列表条目。
// 职责：反序列化 `/repos/{owner}/{repo}/contributors` 返回数组元素。
// 使用：helper/system/chronicle 交叉补全贡献者邮箱与提交次数。
// 边界：不同邮箱可能被 Gitee 返回为多条记录，需由 helper 归并去重。
type GiteeContributorResponse struct {
	Email         string `json:"email"`
	Name          string `json:"name"`
	Contributions int    `json:"contributions"`
}

// GiteeCommitParent 描述提交的父节点引用。
// 职责：统计父节点数量以识别合并提交。
// 使用：由 GiteeCommitResponse.Parents 解码。
// 边界：仅读取 SHA，不递归拉取父提交详情。
type GiteeCommitParent struct {
	SHA string `json:"sha"`
}

// GiteeCommitResponse 描述 Gitee Open API v5 提交列表中的单条提交响应。
// 职责：反序列化 `/repos/{owner}/{repo}/commits` 返回数组元素。
// 使用：helper/system/chronicle 拉取远端主分支提交时解码。
// 边界：只保留星纪展示与归属所需字段，忽略文件 diff 等无关字段。
type GiteeCommitResponse struct {
	SHA     string              `json:"sha"`
	Commit  GiteeCommitDetail   `json:"commit"`
	Author  *GiteeUserBrief     `json:"author"`
	Parents []GiteeCommitParent `json:"parents"`
}

// GiteeTagCommit 描述 Gitee 标签指向的提交摘要。
// 职责：承接标签对应的提交哈希与时间。
// 使用：由 GiteeTagResponse 嵌套解码。
// 边界：Gitee 部分标签时间可能为空，由 helper 回退匹配提交日期。
type GiteeTagCommit struct {
	SHA  string    `json:"sha"`
	Date time.Time `json:"date"`
}

// GiteeTagResponse 描述 Gitee Open API v5 标签列表中的单条标签响应。
// 职责：反序列化 `/repos/{owner}/{repo}/tags` 返回数组元素。
// 使用：helper/system/chronicle 拉取主分支版本标签时解码。
// 边界：不区分轻量标签与附注标签，统一按名称与提交哈希对齐。
type GiteeTagResponse struct {
	Name   string         `json:"name"`
	Commit GiteeTagCommit `json:"commit"`
}
