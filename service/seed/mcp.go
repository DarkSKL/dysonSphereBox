package seed

// 文件职责：接入原生种子 MCP 工具。使用：供 Agent 服务调用。边界：不借用桌面扫描槽。

import (
	"DysonSphereBox/helper/seed/mcp"
	"context"
	"encoding/json"
)

// ExecuteMCP 职责：执行搜索或星系查询。使用：异步工具传入取消上下文与进度回调。边界：不依赖前端或 Wails 事件。
func (s *Service) ExecuteMCP(ctx context.Context, operation string, payload json.RawMessage, progress func(json.RawMessage)) (json.RawMessage, error) {
	return mcp.Execute(ctx, operation, payload, progress)
}
