package environment

// 文件职责：提供机甲与球壳的本机管理绑定。
// 使用：环境页与市场导入共用同一套目录确认、操作登记和文件保护。
// 边界：机甲写入已确认的游戏目录和本机镜像，球壳仅写本机库，日志不保存编码。

import (
	"fmt"
	"strings"

	"DysonSphereBox/core"
	env "DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/sphereblueprint"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// MechaPreviewDetail 职责：组合机甲列表身份与外观摘要；使用：本机机甲预览；边界：嵌入字段以平铺的 JSON 返回，不包含路径或体素原文。
type MechaPreviewDetail struct {
	// Asset 职责：保留列表身份；使用：预览标题和文件信息；边界：仅通过本轮扫描获取。
	Asset env.ManagedAsset `json:"asset"`
	// MechaAppearance 职责：传递已解析的外观；使用：展示配色和骨骼；边界：装甲不完整时保留警告。
	env.MechaAppearance
}

// GetMechaPreview 职责：按本机扫描编号读取机甲预览；使用：打开外观透视器；边界：解析失败不影响原文件，不接受文件路径。
func (s *EnvironmentManagerService) GetMechaPreview(id string) (MechaPreviewDetail, error) {
	item, appearance, err := env.LoadMechaPreviewByID(id)
	if err != nil {
		return MechaPreviewDetail{}, err
	}
	return MechaPreviewDetail{Asset: item, MechaAppearance: appearance}, nil
}

// ShellPreviewDetail 职责：展示本机球壳预览；使用：本机球壳查看器；边界：仅包括已校验的编码和结构。
type ShellPreviewDetail struct {
	// Asset 职责：资源条目；使用：展示本机球壳预览；边界：仅使用本轮扫描的文件。
	Asset env.ManagedAsset `json:"asset"`
	// Code 职责：原始编码；使用：展示本机球壳预览；边界：可复制但不记日志。
	Code string `json:"code"`
	// Blueprint 职责：已解析结构；使用：展示本机球壳预览；边界：不返回损坏的载荷。
	Blueprint *sphereblueprint.Blueprint `json:"blueprint"`
	// Kind 职责：球壳类型；使用：展示本机球壳预览；边界：仅一至四。
	Kind int `json:"kind"`
	// KindLabel 职责：中文类型；使用：展示本机球壳预览；边界：不推断游戏施工进度。
	KindLabel string `json:"kindLabel"`
	// GameVersion 职责：游戏版本；使用：展示本机球壳预览；边界：来自编码头。
	GameVersion string `json:"gameVersion"`
	// LayerCount 职责：总层数；使用：展示本机球壳预览；边界：排除空槽。
	LayerCount int `json:"layerCount"`
	// VisibleLayerCount 职责：可见层数；使用：展示本机球壳预览；边界：按游戏视图掩码。
	VisibleLayerCount int `json:"visibleLayerCount"`
	// HiddenLayerCount 职责：隐藏层数；使用：展示本机球壳预览；边界：不含空槽。
	HiddenLayerCount int `json:"hiddenLayerCount"`
	// OrbitCount 职责：太阳帆轨道数；使用：展示本机球壳预览；边界：包含停用轨道。
	OrbitCount int `json:"orbitCount"`
	// EnabledOrbitCount 职责：启用轨道数；使用：展示本机球壳预览；边界：与可见性独立。
	EnabledOrbitCount int `json:"enabledOrbitCount"`
	// NodeCount 职责：节点总数；使用：展示本机球壳预览；边界：包含隐藏层。
	NodeCount int `json:"nodeCount"`
	// FrameCount 职责：框架总数；使用：展示本机球壳预览；边界：不推导缺失边。
	FrameCount int `json:"frameCount"`
	// ShellCount 职责：壳面总数；使用：展示本机球壳预览；边界：仅统计显式壳面。
	ShellCount int `json:"shellCount"`
	// HasCellColors 职责：是否存在逐格涂装；使用：展示本机球壳预览；边界：任一层含颜色即为真。
	HasCellColors bool `json:"hasCellColors"`
}

// GetShellPreview 职责：复用原版解析器统计球层与帆轨道；使用：本机球壳预览；边界：未知编号及异常编码不返回半成品。
// 逻辑流：按编号重新定位 => 解析 DYBP => 汇总各层结构与轨道启用状态。
func (s *EnvironmentManagerService) GetShellPreview(id string) (ShellPreviewDetail, error) {
	item, code, err := env.LoadShellPreviewByID(id)
	if err != nil {
		return ShellPreviewDetail{}, err
	}
	model, err := sphereblueprint.Parse(code)
	if err != nil {
		return ShellPreviewDetail{}, err
	}
	labels := [...]string{"", "单层球壳", "多层球壳", "太阳帆轨道", "完整戴森球"}
	out := ShellPreviewDetail{Asset: item, Code: code, Blueprint: model, Kind: model.Type, KindLabel: labels[model.Type], GameVersion: model.GameVersion, LayerCount: len(model.Layers), OrbitCount: len(model.Orbits)}
	for _, layer := range model.Layers {
		if layer.Visible {
			out.VisibleLayerCount++
		} else {
			out.HiddenLayerCount++
		}
		out.NodeCount += len(layer.Nodes)
		out.FrameCount += len(layer.Frames)
		out.ShellCount += len(layer.Shells)
		out.HasCellColors = out.HasCellColors || layer.CellColors != ""
	}
	for _, orbit := range model.Orbits {
		if orbit.Enabled {
			out.EnabledOrbitCount++
		}
	}
	return out, nil
}

// ListMechas 职责：合并游戏与镜像中的机甲；使用：本机列表；边界：搜索不创建游戏目录。
func (s *EnvironmentManagerService) ListMechas(keyword string) ([]env.ManagedAsset, error) {
	return env.ScanManagedAssets("mecha", keyword)
}

// ListShells 职责：列出本机球壳；使用：球壳管理；边界：只展示合法 DYBP 文本。
func (s *EnvironmentManagerService) ListShells(keyword string) ([]env.ManagedAsset, error) {
	return env.ScanManagedAssets("shell", keyword)
}

// mechaDestination 职责：确认缺失的默认目录；使用：首次导入或打开目录；边界：用户取消或无桌面环境时拒绝创建。
func (s *EnvironmentManagerService) mechaDestination() (env.RootResolution, error) {
	root := (env.Resolver{}).ResolveMechaRoot()
	if root.Path == "" {
		return root, fmt.Errorf("请先选择机甲皮肤目录")
	}
	if root.NeedConfirm {
		if core.GLOBAL.RuntimeContext == nil {
			return root, fmt.Errorf("请先确认机甲皮肤目录")
		}
		answer, err := runtime.MessageDialog(core.GLOBAL.RuntimeContext, runtime.MessageDialogOptions{
			Type: runtime.QuestionDialog, Title: "创建机甲皮肤目录", Message: "未发现游戏机甲皮肤目录，是否创建以下目录？\n" + root.Path,
			DefaultButton: "No", CancelButton: "No", Buttons: []string{"Yes", "No"},
		})
		if err != nil {
			return root, err
		}
		if !strings.EqualFold(answer, "yes") {
			return root, fmt.Errorf("已取消创建机甲皮肤目录")
		}
		root.NeedConfirm = false
		root.Confidence = "confirmed"
	}
	return root, nil
}

// ImportMechas 职责：批量导入机甲并保留本机镜像；使用：本地和市场；边界：确认后按需建目录，冲突时不覆盖。
func (s *EnvironmentManagerService) ImportMechas(paths []string) (EnvironmentOperationResult, error) {
	if len(paths) == 0 {
		return EnvironmentOperationResult{}, fmt.Errorf("请选择机甲皮肤文件")
	}
	root, err := s.mechaDestination()
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	return s.runRecordedEnvironmentOperation("import", "mecha", "", map[string]interface{}{"count": len(paths)}, func() (EnvironmentOperationResult, error) {
		if err := env.ImportManagedFiles("mecha", paths, root); err != nil {
			return EnvironmentOperationResult{}, err
		}
		return EnvironmentOperationResult{Message: fmt.Sprintf("已导入 %d 个机甲皮肤", len(paths))}, nil
	})
}

// ImportShellFiles 职责：导入球壳文本到便携库；使用：本地选择及市场下载；边界：不写游戏蓝图目录。
func (s *EnvironmentManagerService) ImportShellFiles(paths []string) (EnvironmentOperationResult, error) {
	return s.runRecordedEnvironmentOperation("import", "shell", "", map[string]interface{}{"count": len(paths)}, func() (EnvironmentOperationResult, error) {
		if err := env.ImportManagedFiles("shell", paths, env.RootResolution{}); err != nil {
			return EnvironmentOperationResult{}, err
		}
		return EnvironmentOperationResult{Message: fmt.Sprintf("已导入 %d 个球壳", len(paths))}, nil
	})
}

// QuickImportShell 职责：导入内联球壳；使用：粘贴或市场导入；边界：不向日志传递正文。
func (s *EnvironmentManagerService) QuickImportShell(name, code string) (EnvironmentOperationResult, error) {
	return s.runRecordedEnvironmentOperation("quick_import", "shell", "", nil, func() (EnvironmentOperationResult, error) {
		if err := env.WriteShellCode(name, code); err != nil {
			return EnvironmentOperationResult{}, err
		}
		return EnvironmentOperationResult{Message: "球壳已存入本机球壳库"}, nil
	})
}

// GetShellCode 职责：读取本地球壳码；使用：复制或预览；边界：拒绝无效编号及非球壳文本。
func (s *EnvironmentManagerService) GetShellCode(id string) (string, error) {
	return env.ShellCode(id)
}

// DeleteMecha 职责：将指定机甲移入快照；使用：本机机甲管理；边界：保留同名异内容的独立镜像。
func (s *EnvironmentManagerService) DeleteMecha(id string) (EnvironmentOperationResult, error) {
	return s.archiveAsset("mecha", id)
}

// DeleteShell 职责：将球壳移入快照；使用：本机球壳管理；边界：不接受磁盘路径。
func (s *EnvironmentManagerService) DeleteShell(id string) (EnvironmentOperationResult, error) {
	return s.archiveAsset("shell", id)
}

// archiveAsset 职责：登记资源删除操作；使用：机甲和球壳；边界：按快照策略执行，不永久删除原内容。
func (s *EnvironmentManagerService) archiveAsset(kind, id string) (EnvironmentOperationResult, error) {
	return s.runRecordedEnvironmentOperation("delete", kind, id, nil, func() (EnvironmentOperationResult, error) {
		if err := env.ArchiveManagedAsset(kind, id); err != nil {
			return EnvironmentOperationResult{}, err
		}
		return EnvironmentOperationResult{Message: "资源已移入应用快照"}, nil
	})
}

// OpenMechaDirectory 职责：打开真实机甲目录；使用：本机资源工具栏；边界：仅在目录已确认时允许创建。
func (s *EnvironmentManagerService) OpenMechaDirectory() error {
	root, err := s.mechaDestination()
	if err != nil {
		return err
	}
	return openDirectory(root.Path)
}

// OpenShellDirectory 职责：打开球壳托管库；使用：本机资源工具栏；边界：仅创建便携库目录。
func (s *EnvironmentManagerService) OpenShellDirectory() error {
	root, err := (env.Resolver{}).LibraryRoot("shells")
	if err != nil {
		return err
	}
	return openDirectory(root)
}
