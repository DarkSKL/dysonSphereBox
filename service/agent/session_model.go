package agent

// 文件职责：捕获单次会话使用的连接和账号作用域。
// 使用：用户发送前完成捕获，工具续轮和异步任务恢复复用。
// 边界：模型切换只影响后续用户请求；账号切换后旧传输禁止复用凭据。

import (
	"errors"

	agentConstant "DysonSphereBox/agent/constant"
	"DysonSphereBox/agent/llm"
	"DysonSphereBox/core"
	"DysonSphereBox/helper/system/account"
)

// runModel 职责：保存固定的运行模型；使用：后台对话与恢复；边界：仅保存在服务内存，不返回给前端。
type runModel struct {
	single, batch uint64 // 捕获模型时的配置代次，仅复用未变更的本地或厂商连接。
	provider      string
	config        llm.Config
}

// snapshotRunModel 职责：原子读取连接配置，捕获账号推理传输；使用：首次发送前；边界：未登录或连接无效直接返回提示。
func (s *AgentService) snapshotRunModel(previous ...runModel) (runModel, error) {
	single, batch := core.ConfigRevision(), s.permissionVersion.Load()
	if len(previous) > 0 {
		model := previous[0]
		if !s.configBusy.Load() && model.config.Model != "" && model.provider != agentConstant.AccountProvider && model.single == single && model.batch == batch {
			return model, nil
		}
	}
	if !s.configBusy.CompareAndSwap(false, true) {
		return runModel{}, errors.New("正在切换模型或权限，请稍后重试")
	}
	defer s.configBusy.Store(false)
	provider := s.activeProvider()
	if provider == agentConstant.AccountProvider {
		baseURL, send, err := account.AccountAIConnection()
		if err != nil {
			return runModel{}, err
		}
		cfg := s.accountLLMConfig(baseURL)
		if cfg.Model == agentConstant.AccountModel {
			cfg.Model = "auto"
		}
		cfg.Request = send
		return runModel{provider: provider, config: cfg}, nil
	}
	if provider == agentConstant.DSHProvider {
		if !s.dshAccount.HasCredentials() {
			return runModel{}, errors.New("请先绑定 DeepSeek 账号")
		}
		cfg := s.dshLLMConfig()
		if cfg.Model == "" {
			return runModel{}, errors.New("请先获取并选择 DeepSeek 模型")
		}
		return runModel{provider: provider, config: cfg}, nil
	}
	cfg := s.llmConfig()
	if cfg.BaseURL == "" || cfg.Model == "" {
		return runModel{}, errors.New("请先配置模型连接")
	}
	if provider != agentConstant.LocalProvider && cfg.APIKey == "" {
		cfg.APIKey = s.resolvedAPIKey(provider, cfg.BaseURL, "")
	}
	return runModel{provider: provider, config: cfg, single: single, batch: batch}, nil
}
