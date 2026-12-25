//go:build !windows && !linux && !darwin

package fileops

// 文件职责：为没有专属移动实现的平台保留普通目录和文件支持。
// 使用：目标已检查为空缺；边界：目录使用系统改名，普通文件仅允许排他创建新名称。

import "os"

// renameNew 职责：移动目录或为普通文件提交新名称；使用：同卷移动；边界：不能链接时不进行覆盖式复制。
func renameNew(source, target string, info os.FileInfo) error {
	if info.IsDir() {
		return os.Rename(source, target)
	}
	if err := PublishNew(source, target); err != nil {
		return err
	}
	return os.Remove(source)
}
