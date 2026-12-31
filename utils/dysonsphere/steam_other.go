//go:build !windows

package dysonsphere

// appendWindowsSteamRoots 在非 Windows 平台跳过注册表和 Program Files 检测。
func appendWindowsSteamRoots(paths *[]string, seen map[string]struct{}) {}
