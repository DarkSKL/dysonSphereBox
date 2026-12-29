//go:build windows

// Package main 职责：提供解压目录中的轻量设计器入口。使用：有权益用户双击。边界：不包含凭据，不读取配置，不能绕开正式进程的在线授权。
package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"golang.org/x/sys/windows"
)

// main 职责：仅启动同目录受支持的盒子程序的独立设计进程；使用：Windows 启动入口；边界：不透传任意参数或网址。
func main() {
	// 入口被复制或改名为主程序时也不能递归拉起自身。真正的主进程会处理此参数并重新核验权益。
	if len(os.Args) > 1 && os.Args[1] == "--theme-designer" {
		return
	}
	exe, err := os.Executable()
	if err == nil {
		dir := filepath.Dir(exe)
		self, _ := os.Stat(exe)
		for _, name := range []string{"DysonSphereBox.exe", "DysonSphereBox_windows_" + runtime.GOARCH + ".exe", "DysonSphereBox-dev.exe", "DysonSphereBox-release-" + runtime.GOARCH + ".exe"} {
			host := filepath.Join(dir, name)
			if info, e := os.Lstat(host); e != nil || !info.Mode().IsRegular() || self != nil && os.SameFile(self, info) {
				continue
			}
			cmd := exec.Command(host, "--theme-designer")
			cmd.Dir = dir
			if e := cmd.Start(); e == nil {
				_ = cmd.Process.Release()
				return
			}
			break
		}
	}
	title, _ := windows.UTF16PtrFromString("主题设计器")
	body, _ := windows.UTF16PtrFromString("无法打开配套的戴森球盒子。请在原解压目录中启动盒子，登录后从「我的主题」打开设计器。")
	_, _ = windows.MessageBox(0, body, title, windows.MB_ICONINFORMATION)
}
