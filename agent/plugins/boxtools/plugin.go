package boxtools

// 文件职责：将生成的本地工具作为独立插件挂载。
// 使用：接受宿主的纯 Go 能力装载函数。边界：不导入服务或其他插件。

import (
	"DysonSphereBox/agent/harness"
	"context"
	"errors"
)

// ID 职责：标识本地盒子插件；使用：保存开关；边界：与工具组和权限域无关。
const ID = "box"

// Deps 职责：输入业务工具表；使用：挂载时读取；边界：不在构造时执行。
type Deps struct {
	Visible   func(string) bool
	LoadSpecs func() []harness.Capability
}

// Plugin 职责：维护盒子能力生命周期；使用：统一装配；边界：不拥有业务服务。
type Plugin struct{ deps Deps }

// New 职责：封装装配参数；使用：插件总入口；边界：没有运行时副作用。
func New(deps Deps) *Plugin { return &Plugin{deps: deps} }

// Manifest 职责：声明插件信息；使用：注册及列表展示；边界：默认启用不授予写入权限。
func (*Plugin) Manifest() harness.PluginMeta {
	return harness.PluginMeta{ID: ID, Name: "盒子工具", Description: "使用本机盒子工具和已授权的业务服务", Category: "box", DefaultEnabled: true}
}

// Mount 职责：整批加载已有业务工具；使用：首次启动和重新启用；边界：不建立网络通道。
func (p *Plugin) Mount(_ context.Context, rt *harness.Runtime) error {
	if p.deps.LoadSpecs == nil {
		return errors.New("缺少盒子工具表")
	}
	if err := rt.RegisterHooks(ID, harness.HookPipeline{VisibleInSession: p.deps.Visible}); err != nil {
		return err
	}
	return rt.ReplaceCapabilities(ID, p.deps.LoadSpecs())
}

// Unmount 职责：结束本次插件挂载；使用：内核先自动废止能力及钩子；边界：不停止其他业务服务。
func (*Plugin) Unmount(context.Context) error { return nil }
