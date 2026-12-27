package agent

// 文件职责：协调本地推理的资源安装、设置和手动启停。使用：模型管理面板与会话循环。边界：引擎管理仅允许用户操作，连接密钥不返回前端。

import (
	resourceAPI "DysonSphereBox/apiDefinition/agent"
	"context"
	"errors"
	"os"
	"path/filepath"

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
	installing, n, id := s.local.Transfer()
	sizes := map[string]int64{}
	engines := map[string]bool{}
	for key, files := range resourceAPI.LocalEngineResources {
		engines[key] = localmodel.Installed(root, key)
		for _, file := range files {
			sizes[key] += file.Size
		}
	}
	for name, file := range resourceAPI.LocalModelResources {
		sizes[name] = file.Size
	}
	models := localmodel.Models(root)
	for _, name := range models {
		if info, e := os.Stat(filepath.Join(root, "models", name)); e == nil {
			sizes[name] = info.Size()
		}
	}
	return LocalModelDTO{Sizes: sizes, Engines: engines, TransferID: id, Installed: localmodel.Installed(root, backend), Models: models, Backend: backend, Recommended: localmodel.PreferredBackend("auto"), Loaded: model, Running: running, Busy: busy, Installing: installing, Bytes: n}, nil
}

// InstallLocalResource 安装引擎或模型，下载使用内置资源，导入打开原生选择器。
func (s *AgentService) InstallLocalResource(kind, selection string) (bool, error) {
	root, err := localmodel.Root()
	if err != nil {
		return false, err
	}
	if kind != "engine" && kind != "model" {
		return false, errors.New("未知资源类型")
	}
	var resource resourceAPI.LocalResource
	name := ""
	path := ""
	if selection != "" {
		name = selection
		if kind == "engine" {
			preference, e := localmodel.Backend(selection)
			if e != nil {
				return false, e
			}
			name = localmodel.PreferredBackend(preference)
			if localmodel.Installed(root, name) {
				return true, nil
			}
			resource = resourceAPI.LocalEngineResources[name][0]
		} else {
			var ok bool
			resource, ok = resourceAPI.LocalModelResources[name]
			if !ok {
				return false, errors.New("未知模型资源")
			}
			if localmodel.CheckModel(root, name) == nil {
				return true, nil
			}
		}
	} else {
		if core.GLOBAL.RuntimeContext == nil {
			return false, errors.New("桌面尚未就绪")
		}
		filter := runtime.FileFilter{DisplayName: "GGUF 模型", Pattern: "*.gguf"}
		if kind == "engine" {
			filter = runtime.FileFilter{DisplayName: "引擎 ZIP", Pattern: "*.zip"}
		}
		path, err = runtime.OpenFileDialog(core.GLOBAL.RuntimeContext, runtime.OpenDialogOptions{Title: "选择可信的本地 AI 资源", Filters: []runtime.FileFilter{filter}})
		if err != nil || path == "" {
			return false, err
		}
	}
	err = s.local.Install(root, kind, path, resource.URL, resource.SHA256, name)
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
	backend, _ := localmodel.Backend(s.readConfig(agentConstant.ConfigKeyLocalBackend))
	if !localmodel.Installed(root, backend) {
		return llm.Config{}, errors.New("请先下载或导入对应的本地引擎")
	}
	cfg, err := s.local.Acquire(ctx, root, model, backend)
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
