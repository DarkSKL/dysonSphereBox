//go:build !windows

package fileops

// 文件职责：在非 Windows 环境排他发布同卷文件。
// 使用：环境批量复制与模组发布共用；边界：不允许替换已有内容，暂存名称由调用方回收。

import "os"

// PublishNew 职责：为同卷暂存文件增加目标名称；使用：仅创建新文件，调用方须回收暂存名称。
// 边界：同名文件存在时直接失败，绝不替换已有文件。
func PublishNew(source, target string) error {
	return os.Link(source, target)
}
