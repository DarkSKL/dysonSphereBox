package market

// 文件职责：注册市场领域桌面绑定。
// 使用：根服务组统一装配。
// 边界：构造时不查询数据库或服务器。

import (
	"DysonSphereBox/core"
	"context"
	"sync"
)

// ServiceGroup 职责：收集资源市场服务；使用：根注册器装配；边界：无启动期副作用。
type ServiceGroup struct {
	// MarketService 职责：提供市场绑定；使用：前端业务仓库；边界：不持有账号凭据。
	MarketService MarketService
}

// RegisterServices 职责：返回 Wails 绑定；使用：进程启动；边界：只返回市场服务。
func (g *ServiceGroup) RegisterServices() []interface{} { return []interface{}{&g.MarketService} }

// MarketService 职责：编排资源市场读写与导入；使用：资源页和模组页；边界：所有网络调用经市场请求适配器。
type MarketService struct {
	// mu 职责：保护选取记录与暂存封面目录表；使用：上传、原生对话框与暂存释放；边界：不持锁执行 IO。
	mu sync.Mutex
	// selected 职责：记录用户确认的本地路径；使用：阻止渲染层任意读盘；边界：仅保留本进程最近选择。
	selected map[[2]string]struct{}
	// stagedCovers 职责：映射裁剪暂存封面文件到其自建临时目录；使用：暂存与释放阶段清理磁盘；边界：仅含本服务创建的临时目录，不触碰用户原文件。
	stagedCovers map[string]string
	// stagedCoverOrder 职责：记录暂存封面登记顺序；使用：超容时淘汰最早的临时封面目录；边界：仅在持有 mu 锁时维护。
	stagedCoverOrder []string
}

// ctx 职责：跟随应用生命周期；使用：市场网络请求；边界：非桌面测试回退后台上下文。
func (s *MarketService) ctx() context.Context {
	if core.GLOBAL.RuntimeContext != nil {
		return core.GLOBAL.RuntimeContext
	}
	return context.Background()
}
