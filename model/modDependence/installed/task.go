package installed

// 文件职责：定义模组安装任务的独立 SQLite 表。
// 使用：由模组任务层登记进度、失败和文件冲突。
// 边界：任务生命周期独立于已安装主包、组件和文件归属。

import "gorm.io/datatypes"

// ModInstallTask 职责：以包 key 持久化最近一次未完成任务；使用：启动恢复、进度读回和继续冲突；边界：成功提交时由上层事务删除。
type ModInstallTask struct {
	// PackageKey 职责：唯一定位任务；使用：开始、继续和删除；边界：与已安装表无外键关联。
	PackageKey string `gorm:"primaryKey;size:255;not null;column:package_key"`
	// RunID 职责：区分同包的不同执行；使用：防止旧进度更新新任务；边界：导入的旧任务没有运行标识。
	RunID string `gorm:"size:64;not null;column:run_id"`
	// RootKey 职责：索引已确认的绝对 BepInEx 根；使用：按根清理和验证继续目标；边界：根不明的旧任务留空。
	RootKey string `gorm:"index;not null;default:'';column:root_key"`
	// State 职责：登记任务状态；使用：冲突查找和启动恢复；边界：只保存 running、failed 和 conflict。
	State string `gorm:"index;size:32;not null;column:state"`
	// Revision 职责：标识同一次执行的快照顺序；使用：条件更新；边界：任务重开时重新计数。
	Revision uint64 `gorm:"not null;column:revision"`
	// Intent 职责：保存包 DTO、版本替换目标、冲突及确认依据；使用：继续冲突；边界：文件归属和实际内容仍由写入方复核。
	Intent datatypes.JSON `gorm:"not null;column:intent"`
	// Snapshot 职责：保存完整的进度快照；使用：跨页面和进程恢复显示；边界：成功状态不入表。
	Snapshot datatypes.JSON `gorm:"not null;column:snapshot"`
}

// TableName 职责：固定独立任务表名；使用：GORM 注册和查询；边界：不会读写稳定安装表。
func (ModInstallTask) TableName() string { return "mod_install_tasks" }
