package dysonsphere

import (
	"os"
	"path/filepath"
	"strings"

	"DysonSphereBox/utils"
	"golang.org/x/sys/windows/registry"
)

// appendWindowsSteamRoots 补充注册表和 Program Files 中的 Steam 路径。
func appendWindowsSteamRoots(paths *[]string, seen map[string]struct{}) {
	for _, registryPath := range []struct {
		key   registry.Key
		path  string
		value string
	}{
		{registry.CURRENT_USER, `Software\Valve\Steam`, "SteamPath"},
		{registry.CURRENT_USER, `Software\Valve\Steam`, "SteamExe"},
		{registry.LOCAL_MACHINE, `Software\WOW6432Node\Valve\Steam`, "InstallPath"},
		{registry.LOCAL_MACHINE, `Software\Valve\Steam`, "InstallPath"},
	} {
		utils.AppendUniquePath(paths, seen, ReadRegistrySteamPath(registryPath.key, registryPath.path, registryPath.value))
	}

	utils.AppendUniquePath(paths, seen, filepath.Join(os.Getenv("ProgramFiles(x86)"), "Steam"))
	utils.AppendUniquePath(paths, seen, filepath.Join(os.Getenv("ProgramFiles"), "Steam"))

}

// ReadRegistrySteamPath 从 Windows 注册表读取 Steam 安装路径。
// 职责：从指定注册表项读取 Steam 安装目录或 steam.exe 路径并规范为目录。
// 使用：SteamRootCandidates 收集 Windows Steam 安装位置时调用。
// 边界：注册表项不存在或读取失败时返回空字符串；不会返回错误打断自动探测。
func ReadRegistrySteamPath(root registry.Key, path string, value string) string {
	key, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer key.Close()

	steamPath, _, err := key.GetStringValue(value)
	if err != nil {
		return ""
	}

	if strings.EqualFold(filepath.Base(steamPath), "steam.exe") {
		return filepath.Dir(steamPath)
	}

	return steamPath
}
