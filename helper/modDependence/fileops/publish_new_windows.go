package fileops

// 文件职责：在 Windows 上排他提交同卷资源暂存文件。
// 使用：环境批量复制与模组发布共用；边界：不请求替换目标，兼容不支持硬链接的便携卷。

import "golang.org/x/sys/windows"

// PublishNew 职责：将已校验的同卷暂存文件移动到目标位置；使用：仅创建新文件，调用方负责回收残留暂存文件。
// 边界：目标被抢先创建时失败，绝不替换已有文件，也不允许跨卷复制。
func PublishNew(source, target string) error {
	from, err := windows.UTF16PtrFromString(source)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(from, to, 0)
}
