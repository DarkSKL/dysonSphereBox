package system

import (
	"context"
	"time"

	"DysonSphereBox/core"
	"DysonSphereBox/helper/gamebridge"
)

// GameBridgeService 职责：向 Wails 提供游戏工具发现接口。
// 使用：游戏插件运行期间按需查询。边界：不启动脚本或执行工具。
type GameBridgeService struct{}

// ListTools 职责：读取当前游戏连接的完整工具目录。
// 使用：前端刷新工具列表。边界：返回后连接释放，动态编号不可跨连接复用。
func (*GameBridgeService) ListTools() (gamebridge.Catalog, error) {
	ctx, cancel := context.WithTimeout(core.GLOBAL.RuntimeContext, 15*time.Second)
	defer cancel()
	return gamebridge.Discover(ctx)
}
