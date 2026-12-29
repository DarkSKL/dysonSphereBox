package agent

// 文件职责：声明 MCP 工具注册代码的生成入口。
// 使用：go generate ./service/agent；边界：不参与运行期逻辑。

//go:generate go run ../../cmd/mcpgen -dir . -pkg agent -out zz_mcp_tools.gen.go -contract-dirs ../../service/environment,../../service/factory,../../service/forum,../../service/market,../../service/modDependence,../../service/multiplayer,../../service/seed,../../service/system
