package market

// 文件职责：原子保存校验后的市场资源。
// 使用：用户确认保存目标后调用。
// 边界：只接受相同后缀的普通文件，不跟随已有符号链接。

import (
	"io"
	"os"
	"path/filepath"
	"strings"
)

// SaveFile 职责：临时写入后再替换用户选定目标；使用：内联和托管资源另存；边界：写入失败保留已有文件。
func SaveFile(target, ext string, source io.Reader) error {
	if !strings.EqualFold(filepath.Ext(target), ext) {
		return Failure("invalidFile", "请保留原文件后缀 "+ext)
	}
	if info, err := os.Lstat(target); err == nil && !info.Mode().IsRegular() || err != nil && !os.IsNotExist(err) {
		return Failure("invalidFile", "无法访问保存目标")
	}
	f, err := os.CreateTemp(filepath.Dir(target), ".dsbox-market-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, copyErr := io.Copy(f, source)
	err = f.Close()
	if copyErr != nil {
		return copyErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), target)
}
