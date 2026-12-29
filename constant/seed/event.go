package seed

// 文件职责：保留种子模块事件名称。使用：上层通知订阅方。边界：不调用运行时。

// SearchProgressEvent 职责：标识有序扫描进度。使用：提交后通知。边界：载荷由上层负责。
const SearchProgressEvent = "seed:searchProgress"

// ProfileChangedEvent 职责：标识方案变化。使用：方案保存后通知。边界：无持久化行为。
const ProfileChangedEvent = "seed:profileChanged"
