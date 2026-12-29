package entry

// 文件职责：为同一安装目录的独立设计窗口提供唯一标识并协调更新。使用：桌面宿主与更新交接。边界：不创建桌面图标，不结束无关进程。

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// SingleID 职责：按安装目录隔离设计器实例；使用：Wails 单实例锁；边界：与主窗标识完全分开。
func SingleID() string {
	exe, _ := os.Executable()
	return fmt.Sprintf("com.dysonspherebox.designer.%x", sha256.Sum256([]byte(strings.ToLower(filepath.Dir(exe)))))
}

// DesignerProfile 职责：隔离设计器的 WebView2 环境；使用：设计器宿主；边界：不复用主窗口缓存的账号数据。
func DesignerProfile() string {
	root, e := os.UserCacheDir()
	if e != nil {
		return ""
	}
	return filepath.Join(root, "DysonSphereBox", "designer", SingleID())
}

// updatePath 职责：定位本程序专用的临时升级信号；使用：两个进程；边界：不读取其他安装目录。
func updatePath() string { return filepath.Join(os.TempDir(), SingleID()+".updating") }

// NotifyUpdate 职责：通知独立进程先保存并退出；使用：主程序已准备交接更新时；边界：不包含账号、令牌或作品。
func NotifyUpdate() {
	_ = os.WriteFile(updatePath(), []byte("update"), 0600)
}

// WatchUpdate 职责：观察同源更新交接；使用：设计器启动后；边界：忽略旧版本已处理的标记和普通关闭。
func WatchUpdate(ctx context.Context, requestClose func()) {
	start := time.Now()
	t := time.NewTicker(300 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if st, err := os.Stat(updatePath()); err == nil && st.ModTime().After(start) {
			requestClose()
			return
		}
	}
}
