package wincommand

import (
	"os/exec"
	"syscall"
)

// HideWindow 隐藏 Windows 子进程的控制台窗口。
func HideWindow(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
