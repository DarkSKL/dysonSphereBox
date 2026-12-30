package agent

// 文件职责：加载开发/服务端专用高级隐藏配置并计算工具可见性签名。
// 使用：注册表过滤、统一权限网关、PromptBuilder 与 插件装配 构建前调用。
// 边界：不提供前端读写接口，不接受模型或用户输入；配置文件异常时由调用方按失败关闭处理，不自动授予工具权限。

import (
	boxtools "DysonSphereBox/agent/tools"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// developerVisibilityFileName 职责：默认服务端隐藏配置文件名；使用：可执行文件同目录；边界：不存在时视为未配置隐藏覆盖。
const developerVisibilityFileName = "agent-visibility.json"

// visibilityConfigFile 描述开发/服务端高级隐藏配置文件结构。
// 职责：保存需要隐藏的工具组与单个工具标识；使用：visibility reload；边界：仅包含名单，不包含普通权限配置或工具执行状态。
type visibilityConfigFile struct {
	HiddenGroups []string `json:"hiddenGroups"`
	HiddenTools  []string `json:"hiddenTools"`
}

// visibilitySnapshot 描述某一时刻生效的高级隐藏集合。
// 职责：合并代码级 Hidden 标记与开发配置文件；使用：可见性与提示词过滤；边界：不修改工具原始元数据。
type visibilitySnapshot struct {
	hiddenGroups map[string]bool
	hiddenTools  map[string]bool
	configPath   string
}

// isHidden 判断给定工具是否被高级隐藏。
// 使用：注册名过滤、网关隐藏校验与提示词构建；边界：工具组隐藏优先覆盖组内所有工具，代码级与配置级隐藏均生效。
func (snapshot visibilitySnapshot) isHidden(spec boxtools.ToolSpec) bool {
	if spec.Hidden {
		return true
	}
	if snapshot.hiddenGroups[spec.Group] {
		return true
	}
	return snapshot.hiddenTools[spec.Name]
}

// hiddenReason 返回工具被隐藏的来源说明。
// 使用：审计日志内部原因字段；边界：不返回给模型或前端。
func (snapshot visibilitySnapshot) hiddenReason(spec boxtools.ToolSpec) string {
	switch {
	case spec.Hidden:
		return "code_hidden"
	case snapshot.hiddenGroups[spec.Group]:
		return "group_hidden"
	case snapshot.hiddenTools[spec.Name]:
		return "tool_hidden"
	default:
		return ""
	}
}

// visibilityPath 职责：定位高级隐藏配置。使用：优先使用环境变量，其次读取可执行文件同目录配置。边界：无法定位时返回空路径。
func (*AgentService) visibilityPath() string {
	if value := strings.TrimSpace(os.Getenv("DSBOX_AGENT_VISIBILITY_FILE")); value != "" {
		return value
	}
	executable, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(executable), developerVisibilityFileName)
}

// loadVisibilitySnapshot 读取并校验高级隐藏配置。
// 使用：所有可见性判断前调用；边界：文件不存在返回空隐藏集合；JSON 无效或字段类型异常返回错误，由调用方失败关闭。
func (s *AgentService) loadVisibilitySnapshot() (visibilitySnapshot, error) {
	snapshot := visibilitySnapshot{
		hiddenGroups: make(map[string]bool),
		hiddenTools:  make(map[string]bool),
		configPath:   s.visibilityPath(),
	}
	if snapshot.configPath == "" {
		return snapshot, nil
	}
	content, err := os.ReadFile(snapshot.configPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return snapshot, nil
		}
		return visibilitySnapshot{}, err
	}
	if len(strings.TrimSpace(string(content))) == 0 {
		return snapshot, nil
	}
	var config visibilityConfigFile
	if err := json.Unmarshal(content, &config); err != nil {
		return visibilitySnapshot{}, errors.New("隐藏配置文件格式错误：" + err.Error())
	}
	for _, group := range config.HiddenGroups {
		if trimmed := strings.TrimSpace(group); trimmed != "" {
			snapshot.hiddenGroups[trimmed] = true
		}
	}
	for _, tool := range config.HiddenTools {
		if trimmed := strings.TrimSpace(tool); trimmed != "" {
			snapshot.hiddenTools[trimmed] = true
		}
	}
	return snapshot, nil
}
