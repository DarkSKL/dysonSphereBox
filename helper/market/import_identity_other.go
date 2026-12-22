//go:build !windows

package market

// 文件职责：预检市场索引在非 Windows 环境中的替换权限。
// 使用：提交前检查现有索引是否可写。
// 边界：不写入或替换索引，不读取资源文件身份。

// checkIndexAccess 职责：保留跨平台预检入口。使用：创建同目录暂存文件前调用。边界：非 Windows 通过实际创建和改名验证目录权限。
func checkIndexAccess(string) error { return nil }
