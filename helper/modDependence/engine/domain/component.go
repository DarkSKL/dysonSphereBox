package domain

// 文件职责：定义安装引擎跨阶段的数据契约。
// 使用：解析、文件准备、执行及历史组件恢复共用。
// 边界：仅承载数据及字段转换，保留旧组件 Raw JSON 兼容性。

import (
	"encoding/json"
	"fmt"

	api "DysonSphereBox/apiDefinition/modDependence"
	"DysonSphereBox/constant/modDependence/artifact"
	"DysonSphereBox/constant/modDependence/source"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/installer/artifactlayout"
	"DysonSphereBox/model/modDependence/installed"
)

// Component 表示一次安装所需的单个组件。
// 职责：携带身份、来源和所选版本的清单。使用：解析结果及组件 Raw 持久化。边界：复用仍需验证现有文件。
type Component struct {
	// PackageKey 职责：记录根包归属；使用：进度和文件清单；边界：依赖组件同样使用根包 key。
	PackageKey string
	// ComponentKey 职责：记录组件版本身份；使用：关联、复用和冲突定位；边界：来自源包或组件记录。
	ComponentKey string
	// Source 职责：记录来源；使用：身份和目录查找；边界：产物获取方式由 ArtifactKind 决定。
	Source source.ModSource
	// Namespace 职责：记录来源命名空间；使用：布局和依赖查询；边界：手动导入可为空。
	Namespace string
	// Name 职责：记录源包名称；使用：布局和持久化；边界：展示可优先使用 DisplayName。
	Name string
	// DisplayName 职责：记录展示名；使用：进度及日志；边界：不可作为组件身份。
	DisplayName string
	// Version 职责：记录组件版本；使用：复用判定和展示；边界：保留来源文本。
	Version string
	// DownloadURL 职责：记录下载地址；使用：下载产物；边界：本地或离线缓存可为空。
	DownloadURL string
	// LocalPath 职责：记录本地产物路径；使用：本地安装；边界：远端安装时可为空。
	LocalPath string
	// ArtifactKind 职责：记录产物类型；使用：决定获取和解包方式；边界：历史空值按远端 ZIP 解释。
	ArtifactKind artifact.ArtifactKind
	// ReuseExisting 职责：标记可复用；使用：跳过准备和写入；边界：调用方须确认文件完整性。
	ReuseExisting bool
	// Dependencies 职责：记录直接依赖；使用：复用时恢复传递依赖；边界：nil 表示历史清单未知。
	Dependencies []api.RemoteModDependencyDTO
}

// ComponentReceipt 职责：把组件元数据及未接管候选保存于本机 Raw；使用：计算稳定登记和复用；边界：仅附加相对路径，禁止用它建立或转移文件归属。
type ComponentReceipt struct {
	// Component 职责：保留原有组件字段；使用：与历史 Raw 共用依赖清单格式；边界：不依赖未接管字段。
	Component
	// UntrackedPaths 职责：记录未接管目标；使用：复核非配置目标存在性；边界：不包含外部文件摘要或绝对路径。
	UntrackedPaths []string `json:"untrackedPaths,omitempty"`
}

// UntrackedInstallPaths 职责：读取并验证组件 Raw 的未接管坐标；使用：归属复用检查；边界：没有此字段的历史 JSON 沿用原有复用行为。
func UntrackedInstallPaths(raw []byte) ([]string, error) {
	var receipt struct {
		Paths json.RawMessage `json:"untrackedPaths"`
	}
	if json.Unmarshal(raw, &receipt) != nil || len(receipt.Paths) == 0 {
		return nil, nil
	}
	var result []string
	if err := json.Unmarshal(receipt.Paths, &result); err != nil || len(result) > fileops.MaxZipEntries {
		return nil, fmt.Errorf("未接管目标的登记格式无效")
	}
	for _, relative := range result {
		if err := validateUntrackedInstallPath(relative); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// File 表示已准备的单个文件。
// 职责：传递目标、内容摘要及归属。使用：后续执行及安装清单。边界：不含回滚或冲突决策状态。
type File struct {
	// PackageKey 职责：根包归属；使用：进度及清单；边界：等于组件的 PackageKey。
	PackageKey string `json:"packageKey"`
	// ComponentKey 职责：组件归属；使用：冲突及卸载；边界：等于组件的 ComponentKey。
	ComponentKey string `json:"componentKey"`
	// SourcePath 职责：记录源文件；使用：后续复制；边界：清理前有效。
	SourcePath string `json:"sourcePath"`
	// TargetPath 职责：记录绝对目标；使用：校验和复制；边界：执行时仍需验证目录链。
	TargetPath string `json:"targetPath"`
	// RelativePath 职责：记录游戏目录内相对目标；使用：清单及卸载；边界：与 TargetPath 一致。
	RelativePath string `json:"relativePath"`
	// Sha256 职责：记录源内容摘要；使用：完整性及冲突校验；边界：十六进制表示。
	Sha256 string `json:"sha256"`
	// FileSize 职责：记录源文件字节数；使用：安装记录；边界：不作为唯一完整性依据。
	FileSize int64 `json:"fileSize"`
	// Tracked 职责：标记是否纳入归属清单；使用：卸载和共享判定；边界：非跟踪文件仍参与复制。
	Tracked bool `json:"tracked"`
}

// Prepared 表示已经准备好的组件产物。
// 职责：将源文件计划和归档路径交给执行层。使用：准备后复制和保存清单。边界：不表示已经写入游戏目录。
type Prepared struct {
	// Component 职责：记录组件身份；使用：安装记录；边界：与 Files 的归属一致。
	Component Component
	// Files 职责：记录文件计划；使用：后续执行；边界：复用组件可为空。
	Files []File
	// Archive 职责：记录准备所用的持久归档；使用：诊断或复用缓存；边界：目录输入或缓存发布失败时为空。
	Archive string
}

// FromPackage 职责：转换远端包并复制已知依赖清单。使用：解析主包和依赖。边界：root 为本次安装的根包 key。
func FromPackage(root string, pack api.RemoteModPackageDTO) Component {
	return Component{
		PackageKey: root, ComponentKey: pack.Key, Source: pack.Source,
		Namespace: pack.Namespace, Name: pack.Name, DisplayName: pack.DisplayName,
		Version: pack.Version, DownloadURL: pack.DownloadURL, LocalPath: pack.LocalPath,
		ArtifactKind: pack.ArtifactKind, Dependencies: append([]api.RemoteModDependencyDTO{}, pack.Dependencies...),
	}
}

// FromInstalledComponent 职责：从组件记录恢复实际版本及 Raw 依赖。使用：构建本地复用候选。边界：当前根包归属由解析器设置。
func FromInstalledComponent(c installed.ModInstalledComponent) Component {
	var raw struct{ Dependencies []api.RemoteModDependencyDTO }
	if err := json.Unmarshal(c.Raw, &raw); err != nil {
		raw.Dependencies = nil
	}
	return Component{
		ComponentKey: c.ComponentKey, Source: source.ModSource(c.Source),
		Namespace: c.Namespace, Name: c.Name, DisplayName: c.DisplayName, Version: c.Version,
		DownloadURL: c.DownloadURL, LocalPath: c.LocalPath, ArtifactKind: artifact.ArtifactKind(c.ArtifactKind),
		ReuseExisting: true, Dependencies: raw.Dependencies,
	}
}

// Descriptor 职责：提取布局命名所需字段。使用：准备目标文件路径。边界：不传递下载和复用状态。
func (c Component) Descriptor() artifactlayout.ArtifactDescriptor {
	return artifactlayout.ArtifactDescriptor{
		ComponentKey: c.ComponentKey, Namespace: c.Namespace, Name: c.Name, DisplayName: c.DisplayName, Version: c.Version,
	}
}
