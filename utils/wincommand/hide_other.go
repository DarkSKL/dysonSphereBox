//go:build !windows

package wincommand

import "os/exec"

// HideWindow 在非 Windows 平台保留默认进程属性。
func HideWindow(command *exec.Cmd) {}
