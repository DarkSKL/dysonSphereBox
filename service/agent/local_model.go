package agent

// 文件职责：协调本地推理的资源安装、设置和手动启停。使用：模型管理面板与会话循环。边界：引擎管理仅允许用户操作，连接密钥不返回前端。

import (
	"context"
	"errors"
	"strings"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/core"
	"DysonSphereBox/helper/agent/audit"
	"DysonSphereBox/helper/agent/llm"
	"DysonSphereBox/helper/agent/localmodel"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// LocalModelStatus 返回资源和进程快照，供管理面板刷新，不触发加载。
func (s *AgentService) LocalModelStatus() (LocalModelDTO, error) {
	root, err := localmodel.Root()
	if err != nil {
		return LocalModelDTO{}, err
	}
	backend, _ := localmodel.Backend(s.readConfig(agentConstant.ConfigKeyLocalBackend))
	model, running, busy := s.local.Status()
	installing, n := s.local.Transfer()
	return LocalModelDTO{Installed: localmodel.Installed(root), Models: localmodel.Models(root), Backend: backend, Loaded: model, Running: running, Busy: busy, Installing: installing, Bytes: n}, nil
}

// InstallLocalResource 安装引擎或模型，空地址打开原生选择器，取消选择不写入资源。
func (s *AgentService) InstallLocalResource(kind, address, digest, name string) (bool, error) {
	root, err := localmodel.Root()
	if err != nil {
		return false, err
	}
	address = strings.TrimSpace(address)
	path := ""
	if address == "" {
		if core.GLOBAL.RuntimeContext == nil {
			return false, errors.New("桌面尚未就绪")
		}
		filter := runtime.FileFilter{DisplayName: "GGUF 模型", Pattern: "*.gguf"}
		if kind == "engine" {
			filter = runtime.FileFilter{DisplayName: "三合一引擎", Pattern: "*.zip"}
		}
		path, err = runtime.OpenFileDialog(core.GLOBAL.RuntimeContext, runtime.OpenDialogOptions{Title: "选择可信的本地 AI 资源", Filters: []runtime.FileFilter{filter}})
		if err != nil || path == "" {
			return false, err
		}
	}
	err = s.local.Install(root, kind, path, address, strings.TrimSpace(digest), strings.TrimSpace(name))
	if err != nil {
		return false, err
	}
	audit.RecordLocal("安装资源", kind)
	return true, nil
}

// SetLocalBackend 保存推理偏好，供设置页调用，下次加载时生效。
func (s *AgentService) SetLocalBackend(value string) error {
	backend, err := localmodel.Backend(value)
	if err != nil {
		return err
	}
	if err = s.configUnit(agentConstant.ConfigKeyLocalBackend).Set(backend); err != nil {
		return err
	}
	audit.RecordLocal("设置推理后端", backend)
	return nil
}

// acquireLocal 解析当前推理配置并借用连接，供手动加载和对话共用，调用方负责释放。
func (s *AgentService) acquireLocal(ctx context.Context, model string) (llm.Config, error) {
	root, err := localmodel.Root()
	if err != nil {
		return llm.Config{}, err
	}
	if !localmodel.Installed(root) {
		return llm.Config{}, errors.New("请先安装完整的三合一引擎")
	}
	cfg, err := s.local.Acquire(ctx, root, model, s.readConfig(agentConstant.ConfigKeyLocalBackend))
	if err == nil {
		audit.RecordLocal("使用本地模型", model)
	}
	return cfg, err
}

// LoadLocalModel 预加载指定模型，供用户检查兼容性，不切换当前对话厂商。
func (s *AgentService) LoadLocalModel(name string) error {
	_, err := s.acquireLocal(context.Background(), name)
	if err == nil {
		s.local.Release()
	}
	return err
}

// StopLocalModel 取消资源安装或卸载本地模型，供设置页释放资源，运行中的对话须先停止。
func (s *AgentService) StopLocalModel() error {
	if err := s.local.Stop(false); err != nil {
		return err
	}
	audit.RecordLocal("停止本地任务", "")
	return nil
}
