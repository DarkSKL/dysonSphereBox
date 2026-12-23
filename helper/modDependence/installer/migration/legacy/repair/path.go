package repair

// 文件职责：提供阻塞目录修复所用的同目录暂存名称。
// 使用：RepairScopedFile 和阻塞目录迁移流程为阻塞文件让出目录名称时调用。
// 边界：只生成名称，文件验证和排他移动由迁移操作处理。

// scopedRepairTempPath 返回迁移过程使用的临时文件路径。
// 职责：为阻塞目录场景生成同目录临时名称。
// 使用：repairScopedFileWithBlockingDirectory 调用。
// 边界：只拼接后缀，不创建文件，也不检查是否存在。
func scopedRepairTempPath(path string) string {
	return path + ".dsb-migrate"
}
