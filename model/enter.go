package model

// 文件职责：定义数据库模型或模型注册模块 enter。
// 使用：由 core 自动迁移并由 service/helper 通过 GORM 读写。
// 边界：不包含远端接口 DTO、服务编排或文件系统操作。

import (
	agentModel "DysonSphereBox/agent/model"
	"DysonSphereBox/model/environment"
	"DysonSphereBox/model/forum"
	"DysonSphereBox/model/modDependence"
	"DysonSphereBox/model/seed"
	"DysonSphereBox/model/system"
	"DysonSphereBox/model/theme"
)

// ModelGroupApp 是模型注册聚合入口的全局实例。
// 职责：保存所有领域模型注册组的单例聚合实例。
// 使用：core/database.go 只通过 RegisterModels 获取需要迁移的模型集合。
// 边界：只用于模型注册，不保存业务数据或执行数据库操作。
var ModelGroupApp = new(ModelGroup)

// ModelGroup 聚合各业务域的 GORM 模型注册器。
// 职责：组合系统领域、Mod 依赖领域、环境管理领域、社区论坛领域与 AI 助手领域模型组。
// 使用：RegisterModels 遍历各领域模型组时读取。
// 边界：这里只组合领域模型组，不直接声明数据库字段或执行迁移逻辑。
type ModelGroup struct {
	// SeedModelGroup 职责：注册地图种子模型。使用：启动迁移。边界：不读写档案。
	SeedModelGroup seed.ModelGroup
	// SystemModelGroup 职责：聚合系统领域配置与日志模型注册器；使用：RegisterModels 收集系统模型时读取；边界：不执行系统配置读写。
	SystemModelGroup system.ModelGroup
	// ModDependenceModelGroup 职责：聚合 Mod 依赖领域模型注册器；使用：RegisterModels 收集安装、依赖和文件记录模型时读取；边界：不执行安装状态迁移逻辑。
	ModDependenceModelGroup modDependence.ModelGroup
	// EnvironmentModelGroup 职责：聚合环境管理领域模型注册器；使用：RegisterModels 收集资源项目、同步文件和存档索引模型；边界：不执行本机目录扫描。
	EnvironmentModelGroup environment.ModelGroup
	// ForumModelGroup 职责：聚合社区论坛本地草稿等持久化模型注册器；使用：RegisterModels 收集论坛本地模型；边界：不保存远端论坛帖子。
	ForumModelGroup forum.ModelGroup
	// ThemeModelGroup 职责：登记本地主题表；使用：主程序迁移；边界：不创建用户作品。
	ThemeModelGroup theme.ModelGroup
	// AgentModelGroup 职责：聚合会话、消息、黑板与游戏动作模型注册器；使用：RegisterModels 收集主控模型；边界：不保存运行时任务或模型连接凭据。
	AgentModelGroup agentModel.ModelGroup
}

// RegisterModels 返回当前应用需要 AutoMigrate 的全部模型。
// 职责：聚合所有领域需要迁移的 GORM 模型。
// 使用：数据库初始化时调用；新增领域模型组必须在这里显式追加。
// 边界：只返回模型指针列表，不执行 AutoMigrate，也不读写数据。
func RegisterModels() []interface{} {
	models := make([]interface{}, 0)
	models = append(models, ModelGroupApp.SystemModelGroup.RegisterModels()...)
	models = append(models, ModelGroupApp.ModDependenceModelGroup.RegisterModels()...)
	models = append(models, ModelGroupApp.EnvironmentModelGroup.RegisterModels()...)
	models = append(models, ModelGroupApp.ForumModelGroup.RegisterModels()...)
	models = append(models, ModelGroupApp.ThemeModelGroup.RegisterModels()...)
	models = append(models, ModelGroupApp.AgentModelGroup.RegisterModels()...)

	models = append(models, ModelGroupApp.SeedModelGroup.RegisterModels()...)
	return models
}
