package modownership

// 文件职责：为两个模组入口提供同一套来源切换确认。
// 使用：持有目录写入锁、完成文件预检后调用，先监听再请求。
// 边界：不写文件或数据库，无桌面上下文或无明确同意一律终止。

import (
	"context"
	"crypto/rand"
	"fmt"
	"sync"
	"time"

	"DysonSphereBox/core"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// request 职责：向桌面发送切换范围。使用：每个请求独立随机编号。边界：不发送绝对路径或本机资源编号。
type request struct {
	// ID 用于应答配对和关闭弹窗。
	ID string `json:"requestId"`
	// Name 为本次切换的模组名。
	Name string `json:"name"`
	// From 和 To 均为来源展示名。
	From string `json:"from"`
	To   string `json:"to"`
	// FileCount 为旧来源受管文件总数，示例最多三条。
	FileCount int      `json:"fileCount"`
	Paths     []string `json:"paths"`
}

// confirmSwitch 职责：集中确认入口。使用：生产只走桌面事件，隔离验证通过包内 overlay 替换。边界：不接受来自安装参数的授权标记。
var confirmSwitch = confirmDesktop

// confirmDesktop 职责：请求桌面确认。使用：切换前调用。边界：无上下文、应用关闭、操作取消或超时均拒绝。
func confirmDesktop(ctx context.Context, req request) error {
	desktop := core.GLOBAL.RuntimeContext
	if desktop == nil {
		return fmt.Errorf("已取消切换模组来源：当前没有可用的确认窗口")
	}
	return waitForDecision(ctx, desktop, req, 120*time.Second, runtime.EventsOn, runtime.EventsEmit)
}

// waitForDecision 职责：监听匹配的首次明确答复。使用：桌面事件适配层调用。边界：并发、过期或错误类型的回包不能授权。
// 逻辑流：生成随机编号，注册监听，发送请求，等待决定，退出时解绑并通知关闭。
func waitForDecision(ctx, desktop context.Context, req request, timeout time.Duration,
	on func(context.Context, string, func(...interface{})) func(), emit func(context.Context, string, ...interface{})) error {
	req.ID = rand.Text()
	answer := make(chan bool, 1)
	deadline := time.Now().Add(timeout)
	var once sync.Once
	stop := on(desktop, "modDependence:sourceSwitchDecision", func(args ...interface{}) {
		if len(args) != 2 {
			return
		}
		id, ok := args[0].(string)
		confirmed, valid := args[1].(bool)
		if !ok || id != req.ID || !valid || !time.Now().Before(deadline) {
			return
		}
		once.Do(func() { answer <- confirmed })
	})
	defer emit(desktop, "modDependence:sourceSwitchClosed", req.ID)
	defer stop()
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	emit(desktop, "modDependence:sourceSwitchRequest", req)
	select {
	case confirmed := <-answer:
		if confirmed && time.Now().Before(deadline) && ctx.Err() == nil && desktop.Err() == nil {
			return nil
		}
	case <-ctx.Done():
	case <-desktop.Done():
	case <-timer.C:
		return fmt.Errorf("已取消切换模组来源：等待确认超时")
	}
	return fmt.Errorf("已取消切换模组来源")
}
