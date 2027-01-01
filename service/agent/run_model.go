package agent

// 文件职责：为独立 Agent 运行解析模型连接配置并管理本地模型借用。
// 使用：主控会话在启动模型执行器前调用。
// 边界：不占用聊天运行槽位，不执行模型请求，不变更用户的连接配置。

import (
	"context"
	"fmt"

	agentConstant "DysonSphereBox/agent/constant"
	"DysonSphereBox/agent/llm"
)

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
