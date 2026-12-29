//go:build !bindings

package main

// 文件职责：启动独立设计器的受限 Wails 宿主。使用：盒内启动或解压目录入口。边界：不初始化主窗、宠物、同步、升级、游戏或社区服务。

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"

	sponsorAPI "DysonSphereBox/apiDefinition/sponsor"
	"DysonSphereBox/core"
	"DysonSphereBox/core/diagnostics"
	"DysonSphereBox/helper/system/account"
	"DysonSphereBox/helper/theme/entry"
	"DysonSphereBox/helper/theme/library"
	"DysonSphereBox/service"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// runDesigner 职责：开设独立进程和单实例锁；使用：main 在解析普通深链前调用；边界：仅注册主题服务，所有读取都需先完成远程赞助核验。
func runDesigner() {
	if err := prepareDesignerHost(); err != nil {
		fmt.Println("无法准备设计器开发服务", err)
		return
	}
	// 只使用独立日志分片，不写主进程的上次退出标记，不重建主库索引。
	if err := diagnostics.Initialize(core.Version); err != nil {
		fmt.Println("初始化设计器日志失败", err)
	}
	defer diagnostics.Default.Close()
	defer diagnostics.CapturePanic("backend.themeDesigner")
	group := &service.ServiceGroupApp.ThemeServiceGroup
	requested := ""
	if len(os.Args) > 2 {
		requested = os.Args[2]
	}
	ready := make(chan struct{})
	group.Configure(ready, true, requested)
	var ctx context.Context
	var closing, allowClose bool
	var lock sync.Mutex
	// 先等待前端把最近一次编辑写入草稿。普通关窗可以因保存错误而取消，切号不能保留旧窗口。
	askClose := func(c context.Context, revoked bool) {
		lock.Lock()
		if closing && !revoked || allowClose {
			lock.Unlock()
			return
		}
		closing = true
		lock.Unlock()
		ack := make(chan bool, 1)
		unlisten := runtime.EventsOnce(c, "theme:flushed", func(args ...any) {
			var ok bool
			if len(args) > 0 {
				ok, _ = args[0].(bool)
			}
			ack <- ok
		})
		runtime.EventsEmit(c, "theme:close", revoked)
		go func() {
			defer unlisten()
			done := true
			select {
			case <-c.Done():
				return
			case done = <-ack:
			case <-time.After(5 * time.Second):
			}
			lock.Lock()
			closing = false
			allowClose = allowClose || revoked || done
			can := allowClose
			lock.Unlock()
			if can {
				runtime.Quit(c)
			}
		}()
	}
	err := wails.Run(&options.App{
		Title: "戴森球盒子 · 主题设计器", Width: 1440, Height: 920, MinWidth: 1024, MinHeight: 720,
		AssetServer: &assetserver.Options{Assets: assets, Middleware: group.Middleware},
		Windows:     &windows.Options{WebviewUserDataPath: entry.DesignerProfile(), DisablePinchZoom: true},
		Bind:        group.RegisterServices(),
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: entry.SingleID(),
			OnSecondInstanceLaunch: func(data options.SecondInstanceData) {
				select {
				case <-ready:
				default:
					return
				}
				runtime.WindowUnminimise(ctx)
				runtime.WindowShow(ctx)
				for _, id := range data.Args {
					if library.ID.MatchString(id) {
						runtime.EventsEmit(ctx, "theme:open", id)
						break
					}
				}
			},
		},
		OnStartup: func(c context.Context) {
			ctx = c
			core.GLOBAL.RuntimeContext = c
			err := account.ServerRequests().Loader.LoadAll(sponsorAPI.VerifyAPI)
			if err == nil {
				err = core.OpenCompanionDatabase()
			}
			if err == nil {
				group.StartDesigner(c, func() { askClose(c, true) })
			}
			close(ready)
			if err != nil {
				_, _ = runtime.MessageDialog(c, runtime.MessageDialogOptions{Type: runtime.WarningDialog, Title: "无法打开设计器", Message: "请先从同目录的盒子登录，并核验第二档赞助权益。"})
				lock.Lock()
				allowClose = true
				lock.Unlock()
				runtime.Quit(c)
				return
			}
			go entry.WatchUpdate(c, func() { askClose(c, false) })
		},
		OnBeforeClose: func(c context.Context) bool {
			lock.Lock()
			can := allowClose
			lock.Unlock()
			if !can {
				askClose(c, false)
			}
			return !can
		},
		OnShutdown: func(context.Context) { group.Shutdown(); _ = core.CloseDatabase() },
	})
	if err != nil {
		fmt.Println("无法启动独立设计器", err)
	}
}
