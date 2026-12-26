package pathops

// 文件职责：复用环境库单段名称和目标占用检查。
// 使用：蓝图、存档及文件移动前校验。
// 边界：不代替根目录授权，不能用只接受普通文件的存在判断替换。

import (
	"fmt"
	"os"
	"strings"
)

// WindowsName 校验 Windows 文件名安全规则。
// 职责：阻止空名称、非法字符、路径穿越、尾随空格点号和保留设备名。
// 使用：RenameSave、RenameBlueprintItem 和 CreateBlueprintFolder 调用。
// 边界：只校验单段文件名，不处理扩展名或目录拼接。
func WindowsName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("名称不能为空")
	}
	if name == "." || name == ".." {
		return "", fmt.Errorf("名称不能是特殊路径")
	}
	if strings.TrimRight(name, " .") != name {
		return "", fmt.Errorf("名称不能以空格或点号结尾")
	}
	if strings.ContainsAny(name, `<>:"/\|?*`) {
		return "", fmt.Errorf("名称包含 Windows 不允许的字符")
	}
	switch strings.ToUpper(name) {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return "", fmt.Errorf("名称不能使用 Windows 保留设备名")
	}
	return name, nil
}

// Occupied 判断文件或目录是否存在。
// 职责：供文件 helper 在写入、移动和删除前做保守冲突检测。
// 使用：MovePathWithinRootSafely 与 MoveFileToSnapshotSafely 调用。
// 边界：访问失败且不是不存在时保守视为存在。
func Occupied(path string) bool {
	_, err := os.Stat(path)
	return !os.IsNotExist(err)
}
