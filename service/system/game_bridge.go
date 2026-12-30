package system

// 文件职责：把应用级游戏桥快照、目录和手动重连暴露给 Wails。
// 使用：系统服务组负责启停并转发节流事件。边界：页面不能创建第二个监听器或直接提交游戏写入。

import (
	"context"
	"sync"
	"time"

	"DysonSphereBox/core"
	"DysonSphereBox/helper/gamebridge"
)

// GameBridgeService 职责：持有状态转发协程的生命周期；使用：绑定只读接口；边界：桥接连接和进档状态由管理器统一拥有。
type GameBridgeService struct {
	mu   sync.Mutex
	done chan struct{}
}

// StartGameBridge 职责：在配置初始化后启动唯一桥接管理器；使用：App.startup；边界：系统组方法不作为 Wails 业务接口注册。
func (group *ServiceGroup) StartGameBridge(ctx context.Context, emit func(gamebridge.BridgeSnapshot)) {
	s := &group.GameBridgeService
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done != nil {
		return
	}
	s.loadGameDir()
	manager := gamebridge.DefaultManager()
	updates, unsubscribe := manager.SubscribeStatus()
	manager.Start(ctx)
	s.done = make(chan struct{})
	go func(done chan struct{}) {
		defer close(done)
		defer unsubscribe()
		for snapshot := range updates {
			if ctx.Err() != nil {
				return
			}
			if emit != nil {
				emit(snapshot)
			}
		}
	}(s.done)
}

// StopGameBridge 职责：回收单例与状态转发；使用：Agent 停止后调用；边界：退出后不会继续触及运行时或数据库。
func (group *ServiceGroup) StopGameBridge() {
	s := &group.GameBridgeService
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done == nil {
		return
	}
	gamebridge.DefaultManager().Stop()
	<-s.done
	s.done = nil
}

// loadGameDir 职责：读取游戏目录作为原生检测的回退路径；使用：启动和主动复查；边界：不在后台轮询中读取 SQLite。
func (s *GameBridgeService) loadGameDir() {
	if core.GLOBAL.Configure != nil && core.GLOBAL.Configure.GameStartFilePath != nil {
		if dir, err := core.GLOBAL.Configure.GameStartFilePath.Get(); err == nil {
			gamebridge.DefaultManager().SetGameDir(dir)
		}
	}
}

// GetStatus 职责：提供页面首次挂载及恢复后的快照；使用：配合状态事件；边界：不触发探测。
func (s *GameBridgeService) GetStatus() gamebridge.BridgeSnapshot {
	return gamebridge.DefaultManager().Snapshot()
}

// ListCapabilities 职责：提供动态能力契约；使用：仅在展示目录时拉取；边界：不携带连接编号，也不授予执行权限。
func (s *GameBridgeService) ListCapabilities() []gamebridge.CapabilityInfo {
	return gamebridge.DefaultManager().CapabilityInfo()
}

// Reconnect 职责：请求重新检测和建连；使用：用户主动检查插件或非标准安装；边界：只等待复检结束，插件反连结果由事件通知。
func (s *GameBridgeService) Reconnect() (gamebridge.BridgeSnapshot, error) {
	s.loadGameDir()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := gamebridge.DefaultManager().Reconnect(ctx)
	return s.GetStatus(), err
}

// ListTools 职责：保留旧版完整目录接口；使用：前端查看原始描述；边界：动态编号只在当前连接有效。
func (s *GameBridgeService) ListTools() (gamebridge.Catalog, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return gamebridge.DefaultManager().Discover(ctx)
}
