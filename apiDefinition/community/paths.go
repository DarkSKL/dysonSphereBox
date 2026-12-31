package community

// 文件职责：维护社区首页桌面客户端使用的相对接口路径常量。
// 使用：由 apiDefinition/community/endpoints.go 与 helper/community 构造请求时引用。
// 边界：仅声明玩家侧相对路径，不包含后台管理路由或服务器基址。

// 社区首页玩家接口路径常量组。
// 职责：集中定义社区首页只读接口路径，避免在 helper/service 中出现魔法字符串。
// 使用：apiDefinition/community/endpoints.go 装配接口描述时读取。
// 边界：仅用于已验证账号会话，不负责查询参数或错误处理。
const (
	// PathStudioOverview 职责：定位创作台聚合查询；使用：StudioOverviewAPI；边界：参数由查询封装补充。
	PathStudioOverview = "/client/community/studio/overview"
)
