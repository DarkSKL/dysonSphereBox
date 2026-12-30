package agent

// 文件职责：实现游戏本体启动 MCP 工具 Handler。
// 使用：工具注册表按 Mod 写入权限域注册 open_game，模型通过 MCP 通过 Steam 启动匹配的戴森球计划，其他目录直接运行 DSPGAME.exe。
// 边界：不修改游戏目录配置、不安装 Mod、不等待游戏退出；实际启动与审计日志由 system.EnvironmentService 负责。

import (
	"context"
	"encoding/json"
	"errors"

	agentConstant "DysonSphereBox/constant/agent"
	agentToolkit "DysonSphereBox/helper/agent/toolkit"
)

// toolOpenGame 启动已保存游戏目录中的戴森球计划游戏本体。
// 职责：校验 Mod 写入权限与依赖服务后调用 EnvironmentService 启动游戏，并返回结果摘要。
// 使用：open_game；边界：受 Mod 写入权限控制，不修改配置、不安装 Mod，也不等待游戏退出。
func (s *AgentService) toolOpenGame(ctx context.Context, args json.RawMessage) (any, error) {
	if !s.allowDomain(agentConstant.DomainMod) {
		return nil, errors.New("Mod 写入工具未启用")
	}
	if err := agentToolkit.Decode(args, &emptyArgs{}); err != nil {
		return nil, err
	}
	if s.Deps.SystemEnvironment == nil {
		return nil, errors.New("游戏环境服务不可用")
	}
	result, err := s.Deps.SystemEnvironment.OpenDysonSphereGame()
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"started":   result.Started,
		"processId": result.ProcessID,
		"message":   result.Message,
	}, nil
}
