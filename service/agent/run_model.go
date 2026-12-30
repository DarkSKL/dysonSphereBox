package agent

// 文件职责：为独立 Agent 运行解析模型连接配置并管理本地模型借用。
// 使用：工具助手与后续游戏助手在启动模型执行器前调用。
// 边界：不占用聊天运行槽位，不执行模型请求，不变更用户的连接配置。

import (
	"context"
	"fmt"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/helper/agent/llm"
)

// acquireRunModel 职责：取得本次运行的模型配置与释放函数；使用：每次运行成功取得配置后 defer release()；边界：仅本地模型需要实际释放，失败时不持有模型借用。
func (s *AgentService) acquireRunModel(ctx context.Context) (llm.Config, func(), error) {
	model, err := s.snapshotRunModel()
	if err != nil {
		return llm.Config{}, nil, err
	}
	return s.borrowRunModel(ctx, model)
}

// borrowRunModel 职责：按模型快照取得可用连接；使用：对话和独立运行在推理前借用，成功后释放；边界：账号传输沿用快照，本地模型加载失败不持有借用。
func (s *AgentService) borrowRunModel(ctx context.Context, model runModel) (llm.Config, func(), error) {
	if model.provider == agentConstant.LocalProvider {
		localConfig, err := s.acquireLocal(ctx, model.config.Model)
		if err != nil {
			return llm.Config{}, nil, fmt.Errorf("本地模型加载失败：%w", err)
		}
		return localConfig, s.local.Release, nil
	}
	return model.config, func() {}, nil
}
