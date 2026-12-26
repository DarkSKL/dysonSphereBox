package system

// 文件职责：保留旧版 system_logs.level 的数字等级。
// 使用：MigrateLegacy 读取 Log.Level 时按这些数值转换历史日志。
// 边界：新日志的字符串等级由 constant/logging 定义。

// LogLevel 表示历史系统日志的数字等级。
// 职责：映射旧表中表示严重程度的整数列。
// 使用：作为旧模型 Log 的 Level 字段类型。
// 边界：不作为 LogEntry 的字段类型。
type LogLevel int

// 日志等级常量职责：保留历史记录中各等级的数值含义。
// 使用：迁移时分别识别调试、警告和错误，其余记录按 Info 处理。
// 边界：旧表中的数值含义固定，不随现行日志展示规则调整。
const (
	// LogLevelDebug 表示调试信息，默认不用于关键业务审计。
	// 职责：标记调试级诊断信息。
	// 使用：开发或排查问题时记录低影响信息。
	// 边界：不应用于用户必须关注的失败或警告。
	LogLevelDebug LogLevel = 10
	// LogLevelInfo 表示普通操作信息。
	// 职责：标记正常完成的普通操作。
	// 使用：安装成功、配置保存、状态变化等常规事件。
	// 边界：不表示异常或需要用户介入。
	LogLevelInfo LogLevel = 20
	// LogLevelWarn 表示需要关注但未阻断流程的异常状态。
	// 职责：标记未阻断但需要关注的状态。
	// 使用：环境未就绪、部分步骤跳过等场景。
	// 边界：不表示操作彻底失败。
	LogLevelWarn LogLevel = 30
	// LogLevelError 表示操作失败或需要用户介入的错误。
	// 职责：标记失败或需要用户处理的错误事件。
	// 使用：安装失败、更新失败、配置写入失败等场景。
	// 边界：记录错误不等于自动恢复，恢复策略由业务流程决定。
	LogLevelError LogLevel = 40
)
