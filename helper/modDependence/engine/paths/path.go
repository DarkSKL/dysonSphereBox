package paths

// 文件职责：统一安装目标路径的比较和历史数据库查询规则。
// 使用：安装计划、文件归属和登记查询使用同一套路径键。
// 边界：只处理路径文本，不验证磁盘、链接和操作根目录。

import (
	"path/filepath"
	"strings"
)

// NormalizeForCompare 生成安装路径的比较键。
// 职责：兼容 Windows 大小写和历史分隔符差异；使用：索引安装文件；边界：不展开环境变量。
func NormalizeForCompare(value string) string {
	native := filepath.FromSlash(strings.ReplaceAll(value, "\\", "/"))
	return strings.ToLower(filepath.ToSlash(filepath.Clean(native)))
}

// Equal 判断两个安装路径的比较键是否相同。
// 职责：判断逻辑路径等价；使用：核对文件计划和历史登记；边界：不比较文件对象身份。
func Equal(left, right string) bool {
	return NormalizeForCompare(left) == NormalizeForCompare(right)
}

// ValuesForQuery 给出用于匹配历史路径拼写的 SQLite 候选值。
// 职责：生成不重复的小写路径候选；使用：查询 lower(target_path)；边界：不执行 SQL。
func ValuesForQuery(value string) []string {
	normalized := NormalizeForCompare(value)
	windows := strings.ReplaceAll(normalized, "/", "\\")
	if windows == normalized {
		return []string{normalized}
	}
	if filepath.Separator == '\\' {
		return []string{windows, normalized}
	}
	return []string{normalized, windows}
}
