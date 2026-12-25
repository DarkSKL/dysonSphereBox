package fileops

// 文件职责：提供文件操作前的路径边界判断与目录冲突清理。
// 使用：安装器删除、解压、清理或迁移文件前调用，避免路径穿越和目录创建冲突。
// 边界：只做路径关系判断和同名普通文件删除，不决定目标路径是否属于某个安装策略。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// RemoveBlockingFile 删除会阻塞目录创建的同名普通文件。
// 职责：在需要创建目录前清除同路径普通文件，避免目录创建失败。
// 使用：解压 zip 目录项前调用，确保目标路径可以安全创建目录。
// 边界：目录会被保留，路径不存在视为成功，不负责校验目标是否位于允许根目录内。
func RemoveBlockingFile(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("拒绝操作符号链接: %s", path)
	}
	if info.IsDir() {
		return nil
	}
	return os.Remove(path)
}

// EnsureSafeDirectory 确保根目录到目标目录的目录链不包含符号链接。
// 职责：在创建或写入文件前逐级检查目录，阻止已存在的链接把写入引出允许根目录。
// 使用：ZIP 解压和环境目录镜像在 MkdirAll 或创建目标文件前调用。
// 边界：只保证检查时的目录链安全，不提供跨进程并发下的原子文件系统事务。
func EnsureSafeDirectory(root string, target string) error {
	root = filepath.Clean(root)
	target = filepath.Clean(target)
	if !IsSubPath(root, target) {
		return fmt.Errorf("目标目录越界: %s", target)
	}
	if err := ensureDirectory(root); err != nil {
		return err
	}
	relativePath, err := filepath.Rel(root, target)
	if err != nil {
		return fmt.Errorf("计算目标目录相对路径失败: %w", err)
	}
	if relativePath == "." {
		return nil
	}
	current := root
	for _, part := range strings.Split(relativePath, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		current = filepath.Join(current, part)
		info, statErr := os.Lstat(current)
		if os.IsNotExist(statErr) {
			if mkdirErr := os.Mkdir(current, 0755); mkdirErr != nil && !os.IsExist(mkdirErr) {
				return fmt.Errorf("创建目标目录失败: %w", mkdirErr)
			}
			info, statErr = os.Lstat(current)
		}
		if statErr != nil {
			return fmt.Errorf("检查目标目录失败: %w", statErr)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("目标目录链包含符号链接: %s", current)
		}
		if !info.IsDir() {
			return fmt.Errorf("目标目录链包含非目录文件: %s", current)
		}
	}
	return nil
}

// ensureDirectory 确保根目录自身是普通目录。
// 职责：为 EnsureSafeDirectory 建立并校验安全检查起点。
// 使用：只由 EnsureSafeDirectory 调用。
// 边界：根目录已有符号链接或普通文件时拒绝，不跟随链接修复路径。
func ensureDirectory(path string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		if err := os.MkdirAll(path, 0755); err != nil {
			return fmt.Errorf("创建目标根目录失败: %w", err)
		}
		info, err = os.Lstat(path)
	}
	if err != nil {
		return fmt.Errorf("检查目标根目录失败: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("目标根目录不能是符号链接: %s", path)
	}
	if !info.IsDir() {
		return fmt.Errorf("目标根目录不是目录: %s", path)
	}
	return nil
}

// IsSubPath 判断目标路径是否位于指定根目录内。
// 职责：校验目标路径是否仍处于允许的根目录范围内。
// 使用：安装器删除、解压、清理或迁移文件前调用，避免路径穿越写出游戏目录或缓存目录。
// 边界：只做路径关系判断，不检查文件是否真实存在。
func IsSubPath(root string, path string) bool {
	root = filepath.Clean(root)
	path = filepath.Clean(path)

	relativePath, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}

	return relativePath == "." || (!strings.HasPrefix(relativePath, ".."+string(filepath.Separator)) && relativePath != "..")
}
