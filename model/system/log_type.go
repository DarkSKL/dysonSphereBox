package system

// 文件职责：保留旧版 system_logs.type 的数字分类。
// 使用：MigrateLegacy 将 Log.Type 的原值写入统一日志的 data.legacyType。
// 边界：现行 LogEntry 不单设该分类列，旧值仅用于解释历史记录。

// LogType 表示历史系统日志的业务分类。
// 职责：映射旧表的分类整数列。
// 使用：作为旧模型 Log 的 Type 字段类型。
// 边界：迁移时保留原值，不据此推断事件等级或触发者。
type LogType int

// 日志类型常量职责：记录旧表分类编码的含义。
// 使用：核对历史操作、配置、安装和安全事件的原始分类。
// 边界：保持历史编码不变，迁移时不依赖枚举名称。
const (
	// LogTypeOperation 表示用户或系统触发的普通操作。
	// 职责：标记普通操作日志。
	// 使用：启动、停止、刷新、查询等非配置/安装类事件。
	// 边界：不用于安装、配置或安全分类事件。
	LogTypeOperation LogType = 1
	// LogTypeConfiguration 表示配置读取、写入或刷新。
	// 职责：标记配置相关日志。
	// 使用：配置保存、游戏路径初始化等场景。
	// 边界：不用于安装文件变更事件。
	LogTypeConfiguration LogType = 2
	// LogTypeInstallation 表示安装、卸载、更新等会修改本地文件或数据库的操作。
	// 职责：标记安装、卸载和更新类日志。
	// 使用：Mod 安装、BepInEx 安装、自更新等场景。
	// 边界：不用于纯状态查询。
	LogTypeInstallation LogType = 3
	// LogTypeSecurity 表示权限、安全校验或可信度相关事件。
	// 职责：标记安全、权限或可信度相关日志。
	// 使用：解释历史记录中的安全校验、来源可信度或权限异常分类。
	// 边界：当前不承载普通错误等级含义。
	LogTypeSecurity LogType = 4
)
