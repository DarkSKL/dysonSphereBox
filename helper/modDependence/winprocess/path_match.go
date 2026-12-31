package winprocess

// 文件职责：封装 Windows 进程路径与无头启动参数的匹配规则。
// 使用：游戏占用检查和无头服务器状态查询共用同一目录匹配规则。
// 边界：只做字符串级规范化和匹配，不解析符号链接、短路径或真实磁盘路径。

import (
	"path/filepath"
	"strings"
)

// isHeadlessProcessForGameDir 判断进程是否属于指定游戏目录的无头服务器。
// 职责：校验命令行包含无头服务器参数，并复用普通游戏进程的路径判断。
// 使用：FindDysonSphereHeadlessProcess 遍历进程列表时调用。
// 边界：命令行或可执行路径缺失时尽量保守匹配，避免误判普通游戏进程。
func isHeadlessProcessForGameDir(process Process, gameDir string, processName string, serverArgument string) bool {
	commandLine := strings.TrimSpace(strings.ToLower(process.CommandLine))
	for _, token := range strings.Fields(commandLine) {
		if token == strings.ToLower(serverArgument) {
			return matchesGameExecutable(process, gameDir, processName)
		}
	}
	return false
}

// matchesGameExecutable 职责：判断候选进程是否来自指定游戏目录。
// 使用：普通游戏和本地服务器共享。边界：只有可执行路径不可读时才匹配命令行开头的完整路径。
func matchesGameExecutable(process Process, gameDir, processName string) bool {
	expectedExe := filepath.Clean(filepath.Join(gameDir, processName))
	if strings.TrimSpace(process.ExecutablePath) != "" {
		return sameWindowsPath(process.ExecutablePath, expectedExe)
	}
	expected := normalizeWindowsPathForCompare(expectedExe)
	commandLine := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(process.CommandLine), "/", `\`))
	for _, prefix := range []string{`"` + expected + `"`, expected} {
		if rest, ok := strings.CutPrefix(commandLine, prefix); ok && (rest == "" || rest[0] == ' ' || rest[0] == '\t') {
			return true
		}
	}
	return false
}

// sameWindowsPath 比较两个 Windows 路径是否等价。
// 职责：统一大小写、斜杠和引号后比较路径。
// 使用：isHeadlessProcessForGameDir 校验进程可执行文件路径。
// 边界：只做字符串规范化，不解析短路径、符号链接或真实磁盘路径。
func sameWindowsPath(left string, right string) bool {
	return normalizeWindowsPathForCompare(left) == normalizeWindowsPathForCompare(right)
}

// normalizeWindowsPathForCompare 将 Windows 路径转换为可比较文本。
// 职责：去除引号、清理路径、统一反斜杠和小写。
// 使用：进程路径和命令行匹配时调用。
// 边界：空路径会被清理为当前目录语义，调用方需结合上下文判断。
func normalizeWindowsPathForCompare(path string) string {
	normalized := strings.Trim(strings.TrimSpace(path), `"`)
	normalized = filepath.Clean(normalized)
	normalized = strings.ReplaceAll(normalized, "/", `\`)
	return strings.ToLower(normalized)
}
