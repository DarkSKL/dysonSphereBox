package agent

// 文件职责：将游戏助手任务登记接入已启用的 MCP 目录。
// 使用：游戏主 Agent 申请任务会话；边界：任务范围与玩家授权由内部调用方确定，当前规划模式没有工具授权。

import (
	"DysonSphereBox/helper/agent/llm"
	"DysonSphereBox/helper/agent/registry"
)

// registerTask 职责：读取当前可执行工具并提供 Schema；使用：注册器建立任务上下文；边界：外层权限实时来自现有工具目录，内层能力须由调用方提供已校验目录。
func (g *GameAssistantService) registerTask(req registry.Request) (registry.Lease, error) {
	req.Available.BoxTools = nil
	req.ToolDefinitions = nil
	if len(req.Requested.BoxTools) > 0 {
		for _, spec := range g.shared.enabledToolSpecs() {
			req.Available.BoxTools = append(req.Available.BoxTools, spec.Name)
			req.ToolDefinitions = append(req.ToolDefinitions, llm.ToolDef{Group: spec.Group, Name: spec.Name, Description: spec.Description, Parameters: spec.InputSchema})
		}
	}
	return g.registry.Register(req)
}
