package agent

// 文件职责：提供 DSH 账号管理入口。使用：模型管理页调用；边界：不切换当前模型，不暴露凭证。

import (
	"DysonSphereBox/constant/logging"
	"DysonSphereBox/core"
	"DysonSphereBox/helper/agent/dsh"
	"DysonSphereBox/helper/system"
	"errors"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// DSHAccount 职责：校验并调度登录、刷新、解绑和取消；使用：模型管理页；边界：不允许前端传入程序或网址。
func (s *AgentService) DSHAccount(action string) (dsh.Account, error) {
	switch action {
	case "cancel":
		s.dshAccount.Stop(false)
		return dsh.Account{}, nil
	case "status", "logout":
	case "login":
		if core.GLOBAL.RuntimeContext == nil {
			return dsh.Account{}, errors.New("桌面环境尚未就绪")
		}
	default:
		return dsh.Account{}, errors.New("不支持的账号操作")
	}
	result, err := s.dshAccount.Run(action, func(link string) { runtime.BrowserOpenURL(core.GLOBAL.RuntimeContext, link) })
	if action != "status" {
		if err != nil {
			system.RecordFailure("agent", "dsh", action, "DeepSeek 账号操作未完成", err, nil)
		} else {
			system.RecordLogSilently(system.LogEntry{Namespace: "agent.dsh." + action, Source: "backend.agent", Level: logging.Info, Action: "DeepSeek 账号操作完成", Data: map[string]interface{}{"status": result.Status}})
		}
	}
	return result, err
}
