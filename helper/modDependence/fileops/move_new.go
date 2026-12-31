package fileops

// 文件职责：提供同卷、不覆盖目标的文件和目录移动。
// 使用：模组批量入库、回滚、蓝图合集和市场版本切换共用。
// 边界：不创建父目录，不替换现有文件或链接，不做跨卷复制。

import (
	"errors"
	"os"
)

// MoveNew 职责：将普通文件或目录移到空缺位置，保留可供 errors.Is 判断的系统错误。
// 使用：提交暂存内容或移回备份；边界：Windows 仅为短暂占用重试，目标冲突或源身份改变时直接停止。
func MoveNew(source, target string) error {
	if err := moveNew(source, target); err != nil {
		return &os.LinkError{Op: "rename", Old: source, New: target, Err: err}
	}
	return nil
}

// checkMoveTarget 职责：每次移动前按字面核对目标空缺；使用：包括 Windows 退避后的复查。
// 边界：悬空链接也算占用，检查失败不能当作空缺；最终排他性由平台提交操作保证。
func checkMoveTarget(target string) error {
	if target == "" {
		return os.ErrInvalid
	}
	if _, err := os.Lstat(target); err == nil {
		return os.ErrExist
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
