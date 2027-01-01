package plugins

// 文件职责：统一装配可选插件。
// 使用：由服务注入既有业务入口和唯一常驻连接。边界：只构造实例，构造阶段不启动任务、访问数据库或连接游戏。

import (
	"DysonSphereBox/agent/harness"
	"DysonSphereBox/agent/plugins/boxtools"
	"DysonSphereBox/agent/plugins/companion"
	"DysonSphereBox/agent/plugins/contextengine"
	"DysonSphereBox/agent/plugins/coordinator"
	game "DysonSphereBox/agent/plugins/gamebridge"
	"DysonSphereBox/agent/plugins/learner"
	bridge "DysonSphereBox/helper/gamebridge"
	"context"
)

// Dependencies 职责：汇集外部资源；使用：宿主按函数签名注入；边界：不依赖具体服务或持久化模型。
type Dependencies struct {
	Visible       func(string, string) bool // 按会话过滤插件，空会话仅供管理目录。
	ContextEngine contextengine.Deps        // 按会话隔离的工作区。
	Learner       learner.Deps              // 仅独立借用学习槽。

	Companion    companion.Deps                                                                               // 只读旁路的独立模型槽和状态事件。
	Coordination coordinator.Deps                                                                             // 会话级规划与工作槽。
	LoadSpecs    func() []harness.Capability                                                                  // 生成工具适配回调。
	Manager      *bridge.Manager                                                                              // 应用生命周期的只借用连接。
	Action       func(context.Context, harness.InvokeRequest, bridge.Capability, map[string]any) (any, error) // 游戏写入网关。
	OnEvent      func(bridge.BridgeEvent)                                                                     // 业务回执与控制权变更。
}

// Build 职责：按统一顺序构造内置插件；使用：宿主迭代注册；边界：禁止插件之间直接传递实例或互相导入。
func Build(deps Dependencies) []harness.Plugin {
	return []harness.Plugin{
		boxtools.New(boxtools.Deps{LoadSpecs: deps.LoadSpecs, Visible: func(id string) bool { return deps.Visible(id, "box") }}),
		game.New(game.Deps{Visible: func(id string) bool { return deps.Visible(id, "game") }, Manager: deps.Manager, Action: deps.Action, OnEvent: deps.OnEvent}),
		coordinator.New(deps.Coordination),
		companion.New(deps.Companion),
		contextengine.New(deps.ContextEngine),
		learner.New(deps.Learner),
	}
}
