package stage

// 文件职责：校验准备阶段使用的目录链和便携文件名。
// 使用：本地读取、缓存创建、归档预检和目标规划。
// 边界：目标目录检查只读，执行方仍需在实际写入前重新检查。

import (
	"fmt"
	"os"
	"path/filepath"

	"DysonSphereBox/helper/modDependence/fileops"
)

// 职责：判断两个绝对路径是否包含同一目录。使用：阻止暂存写入游戏或导入来源。边界：用文件身份补足 Windows 短路径等别名；不存在的目录仅比较路径文本。
func directoryContains(root, path string) bool {
	if fileops.IsSubPath(root, path) {
		return true
	}
	rootInfo, err := os.Lstat(root)
	if err != nil {
		return false
	}
	for {
		if info, err := os.Lstat(path); err == nil && os.SameFile(rootInfo, info) {
			return true
		}
		parent := filepath.Dir(path)
		if parent == path {
			return false
		}
		path = parent
	}
}

// 职责：逐层拒绝链接和非目录。使用：安全读取或创建指定根。边界：只在 create 为真时创建缺失目录。
func directoryChain(dir string, create bool) error {
	parent := filepath.Dir(dir)
	if parent != dir {
		if err := directoryChain(parent, create); err != nil {
			return err
		}
	}
	info, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		if !create {
			return nil
		}
		if err := os.Mkdir(dir, 0o755); err != nil && !os.IsExist(err) {
			return err
		}
		info, err = os.Lstat(dir)
	}
	if err != nil {
		return err
	}
	if info.Mode().Type() != os.ModeDir {
		return fmt.Errorf("路径包含链接、重解析点或非目录：%q", dir)
	}
	return nil
}

// 职责：打开已确认的普通文件。使用：归档及本地源文件快照。边界：比较打开前后的文件身份，拒绝同名替换。
func openRegular(root *os.Root, name string) (*os.File, os.FileInfo, error) {
	before, err := root.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("拒绝读取链接或特殊文件：%q", name)
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, nil, err
	}
	actual, err := file.Stat()
	if err != nil || !actual.Mode().IsRegular() || !os.SameFile(before, actual) {
		file.Close()
		return nil, nil, fmt.Errorf("源文件在读取前发生变化：%q", name)
	}
	return file, before, nil
}
