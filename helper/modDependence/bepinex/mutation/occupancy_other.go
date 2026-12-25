//go:build !windows

package mutation

// 文件职责：为非 Windows 下的框架事务提供占用检查入口。
// 使用：跨平台测试和编译；边界：由实际系统移动操作报告占用或权限问题。

// checkDeleteAccess 职责：保留 Windows 删除共享探测接口；使用：移动前调用；边界：非 Windows 不预设 Windows 文件共享语义。
func checkDeleteAccess(string) error { return nil }
