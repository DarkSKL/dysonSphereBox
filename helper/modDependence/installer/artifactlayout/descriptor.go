package artifactlayout

// 文件职责：定义 artifact 布局算法需要的最小描述信息。
// 使用：安装引擎通过 domain.Component.Descriptor 提取命名字段，历史迁移从文件和组件登记中还原相同信息。
// 边界：只承载命名候选字段，不包含下载地址、安装状态、数据库标签或文件系统行为。

// ArtifactDescriptor 描述布局算法需要的 artifact 命名信息。
// 职责：以最小字段承载目录命名候选值。
// 使用：安装规划和历史迁移将该描述传给布局规则，确定组件目录名及目标相对路径。
// 边界：不保存下载地址或安装状态，也不直接持久化。
type ArtifactDescriptor struct {
	// ComponentKey 职责：记录组件唯一 key；使用：目录命名兜底和前缀识别；边界：可为空但会降低命名质量。
	ComponentKey string
	// Namespace 职责：记录来源命名空间（Thunderstore owner）；使用：与 Name 组成 R2 同款 Owner-Name 目录名；边界：为空时尝试从 ComponentKey 解析。
	Namespace string
	// Name 职责：记录组件原始名称；使用：与 Namespace 组成目录名，或在无命名空间时作为目录名候选；边界：会经过路径片段清洗。
	Name string
	// DisplayName 职责：记录组件显示名；使用：Owner-Name 无法用作目录名时作为候选；边界：不保证唯一。
	DisplayName string
	// Version 职责：记录组件版本；使用：保留给调用方扩展诊断；边界：当前布局算法不直接拼接版本。
	Version string
}
