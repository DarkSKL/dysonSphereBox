package seed

// 文件职责：注册原生种子服务。使用：根注册器与退出流程调用。边界：零值不访问数据库或启动计算。

import "context"

// ServiceGroup 职责：统一服务实例。使用：Wails 和 Agent 共用。边界：不创建额外扫描器。
type ServiceGroup struct {
	// SeedService 地图种子服务实例。
	SeedService Service
}

// RegisterServices 职责：注册桌面接口。使用：根服务聚合调用。边界：不启动后台任务。
func (g *ServiceGroup) RegisterServices() []interface{} { return []interface{}{&g.SeedService} }

// ReleaseResources 职责：关闭活动扫描。使用：退出时先停搜再等水位落盘。边界：超时返回上下文错误，保留可恢复进度。
func (g *ServiceGroup) ReleaseResources(ctx context.Context) error {
	s := &g.SeedService
	s.mu.Lock()
	s.closed = true
	job := s.active
	if job != nil {
		job.requestPause()
	}
	s.mu.Unlock()
	if job == nil {
		return nil
	}
	select {
	case <-job.done:
		return job.err
	case <-ctx.Done():
		return ctx.Err()
	}
}
