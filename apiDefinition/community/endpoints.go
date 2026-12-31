package community

// 文件职责：声明社区首页相关玩家接口的 HTTP 策略与请求目录。
// 使用：由 apiDefinition/boxServer/catalog.go 统一装配，供 helper/community 发起请求。
// 边界：只声明策略元数据，不执行网络请求或业务校验。

import api "DysonSphereBox/apiDefinition"

// Endpoints 返回社区首页领域的全部盒子服务器接口描述。
// 职责：向根请求目录暴露社区首页接口列表供启动装配校验。
// 使用：apiDefinition/boxServer/catalog.go 的 Endpoints 调用。
// 边界：返回独立切片，调用方修改切片不影响内部变量。
func Endpoints() []*api.ApiDesc {
	return []*api.ApiDesc{StudioOverviewAPI, ActivityDetailAPI, ActivityActionAPI, UserGovernanceStatusAPI, MuteUserAPI, UnmuteUserAPI, BanUserAPI, UnbanUserAPI}
}
