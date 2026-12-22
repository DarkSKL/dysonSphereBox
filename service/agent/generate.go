package agent

// 文件职责：声明 MCP 工具注册代码的生成入口。
// 使用：go generate ./service/agent；边界：不参与运行期逻辑。

//go:generate go run ../../cmd/mcpgen -dir . -pkg agent -out zz_mcp_tools.gen.go -order tools_environment.go,tools_mod.go,tools_blueprint.go,tools_multiplayer.go
