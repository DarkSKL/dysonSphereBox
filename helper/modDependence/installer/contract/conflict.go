package contract

// 文件职责：定义远端 Mod 安装冲突处理的前后端传输契约。
// 使用：installer 实现层在复制文件遇到冲突时生成，service 层接收前端选择后再传回 installer 继续执行。
// 边界：只表达冲突上下文和用户选择，不直接读取文件、修改安装会话或执行覆盖/跳过操作。

import "strings"

// InstallConflictAction 表示用户对安装冲突的处理方式。
// 职责：定义安装文件冲突的可选处理动作。
// 使用：前端弹窗选择覆盖、跳过或终止安装后传回安装器继续执行。
// 边界：未知动作会被 ContinueRemoteModPackageInstall 拒绝。
type InstallConflictAction string

const (
	// InstallConflictActionOverwrite 职责：覆盖当前目标文件，并把该文件的管理权转给当前安装包；使用：用户明确选择覆盖冲突时传入；边界：覆盖前会备份旧文件。
	InstallConflictActionOverwrite InstallConflictAction = "overwrite"
	// InstallConflictActionSkip 职责：跳过当前目标文件，不写入当前安装包文件清单；使用：用户选择保留已有文件时传入；边界：可能导致组件部分文件未安装。
	InstallConflictActionSkip InstallConflictAction = "skip"
	// InstallConflictActionFail 职责：终止当前安装，并保留失败状态给用户重新处理；使用：用户放弃处理冲突时传入；边界：会进入失败/清理流程。
	InstallConflictActionFail InstallConflictAction = "fail"
)

// 职责：定义冲突目标的稳定类型；使用：文件规划、任务续办和前端动作判定；边界：未知值不授予覆盖许可。
const (
	// ConflictTargetFile 职责：标记普通文件占位；使用：展示可确认覆盖的原目标；边界：真正覆盖前仍须复核内容和归属。
	ConflictTargetFile = "file"
	// ConflictTargetDirectory 职责：标记目录占位；使用：给出跳过或中止操作；边界：安装器不把目录替换为文件。
	ConflictTargetDirectory = "directory"
	// ConflictTargetMissing 职责：标记文件已缺失但仍有归属冲突；使用：指明当前路径状态；边界：缺失不授予接管其它模组登记的权限。
	ConflictTargetMissing = "missing"
	// ConflictTargetUnknown 职责：标记无法判定或不支持的类型；使用：限制冲突处理动作；边界：不将未知类型猜成可覆盖文件。
	ConflictTargetUnknown = "unknown"
)

// InstallConflictDTO 描述一次需要用户处理的文件冲突。
// 职责：向前端描述目标文件冲突、来源组件和已有文件归属。
// 使用：通过 Wails 事件、安装快照和继续安装接口在前后端之间传递冲突上下文。
// 边界：只描述一次冲突，不代表整个安装会话状态。
type InstallConflictDTO struct {
	// PackageKey 职责：记录发生冲突的安装包 key；使用：前端继续安装时定位会话；边界：必须来自当前安装会话。
	PackageKey string `json:"packageKey"`
	// ComponentKey 职责：记录冲突文件所属组件 key；使用：组件级冲突决策复用；边界：不能为空。
	ComponentKey string `json:"componentKey"`
	// ComponentName 职责：记录冲突组件名称；使用：前端弹窗展示；边界：不作为唯一标识。
	ComponentName string `json:"componentName"`
	// ComponentVersion 职责：记录冲突组件版本；使用：前端展示和审计；边界：不做版本比较。
	ComponentVersion string `json:"componentVersion"`
	// TargetPath 职责：记录冲突目标绝对路径；使用：前端提示和后续决策匹配；边界：仅本机展示，不给前端直接操作。
	TargetPath string `json:"targetPath"`
	// RelativePath 职责：记录冲突目标相对游戏目录路径；使用：数据库匹配和前端简短展示；边界：由规划阶段生成。
	RelativePath string `json:"relativePath"`
	// TargetKind 职责：记录生成冲突时的目标类型；使用：动作判定和继续授权匹配；边界：旧快照可以缺省。
	TargetKind string `json:"targetKind,omitempty"`
	// OverwriteBlockedReason 职责：标记已确认不可覆盖及其原因；使用：弹窗与继续安装；边界：旧快照缺省时仍要复核当前归属。
	OverwriteBlockedReason string `json:"overwriteBlockedReason,omitempty"`
	// IncomingSha256 职责：记录即将写入文件哈希；使用：判断是否与已有文件相同；边界：目录冲突时可能为空。
	IncomingSha256 string `json:"incomingSha256"`
	// ExistingSha256 职责：记录现有目标文件哈希；使用：前端说明冲突差异；边界：目录冲突或读取失败时可能为空。
	ExistingSha256 string `json:"existingSha256"`
	// ExistingPackageKey 职责：记录现有文件所属包 key；使用：提示覆盖会影响哪个包；边界：非受管理文件可能为空。
	ExistingPackageKey string `json:"existingPackageKey"`
	// ExistingPackageName 职责：记录现有文件所属包名称；使用：前端展示冲突来源；边界：非受管理文件可能为空。
	ExistingPackageName string `json:"existingPackageName"`
	// ExistingComponentKey 职责：记录现有文件所属组件 key；使用：诊断共享文件；边界：非受管理文件可能为空。
	ExistingComponentKey string `json:"existingComponentKey"`
	// ExistingComponentName 职责：记录现有文件所属组件名称；使用：前端展示冲突来源；边界：非受管理文件可能为空。
	ExistingComponentName string `json:"existingComponentName"`
	// ExistingComponentVersion 职责：记录现有文件所属组件版本；使用：前端展示冲突来源；边界：非受管理文件可能为空。
	ExistingComponentVersion string `json:"existingComponentVersion"`
	// Message 职责：保存用户可读冲突说明；使用：前端弹窗标题或详情；边界：不用于程序分支。
	Message string `json:"message"`
}

// ConflictTargetKind 职责：读取明确的目标类型并兼容旧快照；使用：处理动作、冲突证据比对；边界：只在缺少字段时识别旧目录提示与现有文件摘要。
func ConflictTargetKind(dto InstallConflictDTO) string {
	switch dto.TargetKind {
	case ConflictTargetFile, ConflictTargetDirectory, ConflictTargetMissing:
		return dto.TargetKind
	case "":
		path := strings.TrimRight(dto.RelativePath, "/\\")
		if path == "" {
			path = strings.TrimRight(dto.TargetPath, "/\\")
		}
		base := path[strings.LastIndexAny(path, "/\\")+1:]
		if base != "" && dto.Message == base+" 已存在且是目录，请跳过或终止安装" {
			return ConflictTargetDirectory
		}
		if strings.TrimSpace(dto.ExistingSha256) != "" {
			return ConflictTargetFile
		}
	}
	return ConflictTargetUnknown
}

// InstallConflictDecisionDTO 记录用户对一次组件文件冲突的选择。
// 职责：保存目标文件、组件和处理动作。
// 使用：前端选择冲突处理方式后传回 ContinueRemotePackageInstall。
// 边界：只表达用户选择，不直接执行文件操作。
type InstallConflictDecisionDTO struct {
	// TargetPath 职责：记录决策对应的目标路径；使用：精确匹配同一个冲突文件；边界：为空时可能按组件复用。
	TargetPath string `json:"targetPath"`
	// ComponentKey 职责：记录决策对应组件；使用：复用同组件后续冲突决策；边界：不能为空。
	ComponentKey string `json:"componentKey"`
	// Action 职责：记录用户选择的冲突动作；使用：归属计划逐文件核对确认；边界：非法值会被服务入口拒绝。
	Action InstallConflictAction `json:"action"`
}
