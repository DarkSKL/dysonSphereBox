package system

// 文件职责：定义地图种子 MCP 异步任务与前端桥接使用的事件名和版本常量。
// 使用：service/system/seed_bridge.go 与前端 seed-mcp-bridge.ts 共同引用；边界：不保存运行状态或业务数据。

const (
	// SeedBridgeProtocolVersion 职责：标识前后端种子桥接消息协议版本；使用：请求/回包校验；边界：升级协议时递增。
	SeedBridgeProtocolVersion = 1
	// SeedBridgeRequestEvent 职责：Go 向后端前端派发种子计算请求的事件名；使用：SeedService.Execute；边界：载荷只含请求号、操作和 JSON 字符串。
	SeedBridgeRequestEvent = "seed:mcpRequest"
	// SeedBridgeCancelEvent 职责：Go 通知前端取消指定桥接请求的事件名；使用：任务取消或应用关闭；边界：载荷只含 requestId。
	SeedBridgeCancelEvent = "seed:mcpCancel"
)
