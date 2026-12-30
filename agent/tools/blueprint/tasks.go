package blueprint

// 文件职责：连接蓝图计划、生成和查回。使用：只向宿主传递有类型的合法参数。边界：不持有任务锁与会话对象。

import (
	"context"
	"strings"

	"DysonSphereBox/agent/tasks"
	"DysonSphereBox/agent/toolkit"
	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/service/environment"
	"DysonSphereBox/service/factory"
)

// Job 职责：传递已校验的生成请求。使用：宿主创建任务。边界：操作身份由宿主从调用上下文补充。
type Job struct {
	PlanID, SaveName, ParentID string        // PlanID 冻结已验证的计划标识和可选保存目标。
	Request                    build.Request // Request 已核验的生成参数，不携带会话凭据。
}

// Host 职责：限定计划与任务访问范围。使用：注入现有会话服务的未导出方法。边界：不允许工具构造身份或访问任务表。
type Host struct {
	Remember    func(quant.Result, int)                                 // Remember 登记求解结果和研究站层数。
	Lookup      func(string) (quant.Result, int, bool)                  // Lookup 仅取未过期的原计划和可信层数。
	Start       func(context.Context, Job) (tasks.TaskResult, error)    // Start 交给原会话启动任务并立即返回句柄。
	Get, Cancel func(context.Context, string) (map[string]any, error)   // Get 查询与取消均由宿主核验原会话身份。
	Save        func(context.Context, SaveArgs) (map[string]any, error) // Save 按任务归属保存结果，已释放内容不能重建。
}

// Tools 职责：组合求解、资源管理与宿主依赖。使用：领域方法装配时绑定。边界：不缓存授权。
type Tools struct {
	Factory     *factory.Service                       // Factory 借用工作台服务，共享量化计划和生成状态。
	Environment *environment.EnvironmentManagerService // Environment 使用已注册的资源库服务处理条目和操作记录。
	Host        Host                                   // Host 限定主控回调，不暴露内部任务表。
	Write       func() error                           // Write 每次写入前复核所属权限域，缺席时拒绝。
}

// write 职责：统一预先检查蓝图写权限。使用：输入有效后检查具体服务。边界：未授权时不泄露参数错误。
func (s Tools) write(ready bool, message string) toolkit.AdaptOptions {
	return toolkit.AdaptOptions{BeforeDecode: toolkit.Authorized(s.Write), Ready: toolkit.Require(ready, message)}
}

// ToolGetBlueprintGeneration 职责：查询已有任务。使用：按任务标识查回。边界：由宿主检查所属会话。
func (s Tools) ToolGetBlueprintGeneration() toolkit.Handler {
	return tasks.ByID(toolkit.AdaptOptions{}, s.Host.Get)
}

// ToolCancelBlueprintGeneration 职责：取消异步生成。使用：沿用原任务归属。边界：取消也需蓝图写权限。
func (s Tools) ToolCancelBlueprintGeneration() toolkit.Handler {
	return tasks.ByID(toolkit.AdaptOptions{BeforeDecode: toolkit.Authorized(s.Write)}, s.Host.Cancel)
}

// SaveArgs 职责：save_generated_blueprint 参数；使用：保存或重试保存生成蓝图；边界：name/parentId 为空沿用任务记录。
type SaveArgs struct {
	// TaskID 职责：异步任务标识；使用：定位已生成的蓝图；边界：必填。
	TaskID string `json:"taskId"`
	// Name 职责：保存名称；使用：覆盖默认保存名；边界：可为空。
	Name string `json:"name"`
	// ParentID 职责：保存目录；使用：覆盖任务目录；边界：可为空。
	ParentID string `json:"parentId"`
}

// ToolSaveGeneratedBlueprint 职责：按已有任务保存蓝图。使用：可选名称与父目录。边界：实际保存、幂等处理与内容释放由宿主控制。
func (s Tools) ToolSaveGeneratedBlueprint() toolkit.Handler {
	return toolkit.Adapt(s.write(s.Host.Save != nil, "蓝图任务服务不可用"), func(in *SaveArgs) (err error) {
		in.TaskID, err = toolkit.TrimText(in.TaskID, "taskId", true, 0)
		in.Name, in.ParentID = strings.TrimSpace(in.Name), strings.TrimSpace(in.ParentID)
		return
	}, s.Host.Save, nil)
}
