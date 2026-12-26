package system

// 文件职责：保留旧版 system_logs 表的字段映射，供历史日志迁移使用。
// 使用：数据库初始化时注册旧表模型，启动阶段由 helper/system/logging.MigrateLegacy 分批读取。
// 边界：迁移保留旧表，现行日志查询和导出使用 LogEntry 索引。

import (
	"time"

	"gorm.io/datatypes"
)

// Log 保存迁移前的旧格式系统操作日志。
// 职责：描述 system_logs 表中的审计日志记录。
// 使用：MigrateLegacy 将旧记录转换为统一日志事件并写入索引。
// 边界：仅描述历史字段，等级映射、缺失值处理和重复记录判断由迁移流程负责。
type Log struct {
	// ID 是日志主键。
	// 职责：提供日志记录的数据库自增标识。
	// 使用：迁移按 ID 递增分批读取，并将原值保存为 legacyID。
	// 边界：索引 ID 使用 legacy- 前缀区分历史记录和新事件。
	ID uint `json:"id" gorm:"primaryKey;autoIncrement;comment:主键ID;column:id;"`
	// Namespace 是日志命名空间，用于区分 system、modDependence、server 等业务域。
	// 职责：标记日志所属顶层业务域。
	// 使用：迁移时与 Module、Event 拼接成统一日志的命名空间。
	// 边界：保留历史值，模型层不推断默认值。
	Namespace string `json:"namespace" gorm:"type:varchar(80);not null;index:idx_logs_scope_time,priority:1;index:idx_logs_event,priority:1;comment:日志命名空间;column:namespace;"`
	// Module 是命名空间下的模块，例如 configuration、installer、process、port。
	// 职责：标记命名空间内的具体功能模块。
	// 使用：迁移时将模块名加上 legacy. 前缀作为来源，并用原模块名拼接命名空间。
	// 边界：只保存稳定模块名，不保存用户展示文案。
	Module string `json:"module" gorm:"type:varchar(80);not null;index:idx_logs_scope_time,priority:2;index:idx_logs_event,priority:2;comment:日志所属模块;column:module;"`
	// Event 是稳定事件名，例如 start、stop、openPort、setConfig。
	// 职责：标记一次可统计的业务事件。
	// 使用：迁移时作为统一日志命名空间的末段。
	// 边界：事件语义由调用方定义，模型层不校验事件枚举。
	Event string `json:"event" gorm:"type:varchar(120);not null;index:idx_logs_event,priority:3;comment:日志事件名称;column:event;"`
	// Level 保存旧表的数字日志等级。
	// 职责：保存日志严重程度。
	// 使用：MigrateLegacy 将其映射为统一日志的字符串等级。
	// 边界：迁移时未匹配的等级按 Info 处理。
	Level LogLevel `json:"level" gorm:"not null;default:20;index:idx_logs_level_time,priority:1;comment:日志等级;column:level;"`
	// Type 是日志类型，用于区分操作、配置、安装和安全等业务分类。
	// 职责：保存日志业务分类。
	// 使用：迁移时将原始数值保留在 data.legacyType 中。
	// 边界：不替代 Namespace、Module、Event 的细粒度语义。
	Type LogType `json:"type" gorm:"not null;default:1;index:idx_logs_type_time,priority:1;comment:日志类型;column:type;"`
	// Content 是面向用户或维护者阅读的日志摘要。
	// 职责：保存用户可读的日志正文。
	// 使用：迁移时作为 action 的来源，空正文使用历史日志占位说明。
	// 边界：不承载结构化字段，结构化信息应放入 Metadata。
	Content string `json:"content" gorm:"type:text;comment:日志正文;column:content;"`
	// Metadata 是结构化扩展信息，用于保存端口、PID、文件路径等不适合做固定列的细节。
	// 职责：保存端口、PID、包 key、路径等扩展上下文。
	// 使用：迁移时解码为事件数据，解析失败时记录 legacyMetadataError。
	// 边界：必须是可序列化 JSON，不作为必填索引字段。
	Metadata datatypes.JSON `json:"metadata" gorm:"comment:结构化扩展信息;column:metadata;"`
	// Error 是失败详情；成功事件保持为空。
	// 职责：保存错误链或失败说明。
	// 使用：迁移时将非空错误说明保存到 data.error.message。
	// 边界：成功事件为空，业务错误恢复策略不在模型层表达。
	Error string `json:"error" gorm:"type:text;comment:错误详情;column:error;"`
	// DateTime 是日志发生时间。
	// 职责：记录日志产生时刻。
	// 使用：迁移时转换为 UTC 事件时间。
	// 边界：缺失时迁移流程使用 Unix 纪元起点并设置 legacyTimeUnknown。
	DateTime *time.Time `json:"dateTime" gorm:"not null;index:idx_logs_scope_time,priority:3;index:idx_logs_level_time,priority:2;index:idx_logs_type_time,priority:2;comment:日志发生时间;column:date_time;"`
}

// TableName 指定历史日志表名。
// 职责：覆盖 GORM 默认表名。
// 使用：GORM 维护旧表结构和迁移流程读取历史记录时调用。
// 边界：只返回静态表名，不执行数据库操作。
func (Log) TableName() string {
	return "system_logs"
}
