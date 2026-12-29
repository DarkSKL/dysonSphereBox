package theme

// 文件职责：在主程序和独立设计器间复用受控主题服务。使用：根注册器和两个桌面入口。边界：启动阶段不读库，生命周期方法不暴露给前端。

import (
	"context"
	"crypto/sha256"
	"net/http"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"DysonSphereBox/core"
	"DysonSphereBox/helper/system/account"
	"DysonSphereBox/helper/theme/access"
	"DysonSphereBox/helper/theme/entry"
	"DysonSphereBox/helper/theme/library"
	"DysonSphereBox/helper/theme/media"
	model "DysonSphereBox/model/theme"
)

// ServiceGroup 职责：聚合本机主题能力；使用：宿主注册；边界：本组只绑定 ThemeService。
type ServiceGroup struct {
	// ThemeService 职责：承接主题库请求；使用：Wails 绑定；边界：不包含其他业务服务。
	ThemeService ThemeService
}

// ThemeService 职责：组织身份核验、预览、应用和个人作品维护；使用：主题库与设计器；边界：不接收可执行代码、外部账户或业务脚本。
type ThemeService struct {
	ready     <-chan struct{}
	designer  bool
	requested string
	verifyMu  sync.Mutex
	mu        sync.RWMutex
	pinned    model.ThemePermit
	locked    bool
	flushBy   time.Time
	online    bool
	notice    string
	reviewMu  sync.Mutex
	pending   *media.Preview
	// picker 仅供宿主内注入选择对话框。绑定不接受调用者指定的图片路径。
	picker func(config bool) (string, error)
	// validated 只缓存最近一次通过完整检查的应用快照摘要，避免每次打开主题库都解析同一份大型配置。
	validated [sha256.Size]byte
	base      string
	stop      context.CancelFunc
}

// RegisterServices 职责：返回可绑定对象；使用：Wails 运行和生成声明；边界：不访问数据库。
func (g *ServiceGroup) RegisterServices() []interface{} { return []interface{}{&g.ThemeService} }

// Configure 职责：配置宿主身份及就绪信号；使用：仅在启动时登记一次；边界：设计器不写主程序账号会话，也不接管清除钩子。
func (g *ServiceGroup) Configure(ready <-chan struct{}, designer bool, requested string) {
	s := &g.ThemeService
	s.ready, s.designer = ready, designer
	if library.ID.MatchString(requested) {
		s.requested = requested
	}
	if !designer {
		account.OnSessionCleared(s.revoke)
		account.OnTokenRenewed(access.Renew)
	}
}

// Start 职责：记录安全的便携根目录并安装设计器资格监察；使用：数据库就绪、开放服务前；边界：不改动主窗口已有启动顺序。
func (g *ServiceGroup) Start(ctx context.Context) {
	g.start(ctx, nil)
}

// StartDesigner 职责：把权限撤回交给独立宿主执行关窗握手；使用：独立窗口启动；边界：不向绑定层暴露回调。
func (g *ServiceGroup) StartDesigner(ctx context.Context, onLock func()) {
	g.start(ctx, onLock)
}

// start 职责：统一记录两个宿主的资源位置；使用：数据库就绪后；边界：仅独立进程启动监视器。
func (g *ServiceGroup) start(ctx context.Context, onLock func()) {
	s := &g.ThemeService
	s.base = filepath.Dir(core.GLOBAL.DBPath)
	s.restoreLocalPermit()
	watch, cancel := context.WithCancel(ctx)
	s.stop = cancel
	if s.designer && onLock != nil {
		go s.watchDesigner(watch, onLock)
	}
}

// Shutdown 职责：停止观察并释放预览暂存；使用：关库前；边界：正常退出不撤销登录。
func (g *ServiceGroup) Shutdown() {
	s := &g.ThemeService
	if s.stop != nil {
		s.stop()
	}
	s.dropPreview()
}

// Middleware 职责：代理本账号的素材请求；使用：组合原应用媒体处理器；边界：只拦截主题路径。
func (g *ServiceGroup) Middleware(next http.Handler) http.Handler {
	s := &g.ThemeService
	return media.Handler(next, func(session, preview, work, ref string) (string, string) {
		if !s.isReady() {
			return "", ""
		}
		grant, err := s.check(core.GLOBAL.DB, session, 1)
		if err != nil {
			return "", ""
		}
		dir := media.Directory(s.base, grant.Owner)
		if preview != "" {
			s.reviewMu.Lock()
			defer s.reviewMu.Unlock()
			p := s.pending
			if p == nil || p.ID != preview || p.Session != session || slices.Contains(p.Missing, ref) {
				return "", ""
			}
			if p.Target != "" && slices.Contains(p.Document.Assets(nil), ref) {
				return p.Path(), dir
			}
			return p.Path(), ""
		}
		// 设计器可展示刚从本机选择、尚未写入作品的受管文件。主程序必须携带作品编号。
		if !s.designer && !library.CanDisplay(core.GLOBAL.DB, grant.Owner, work, ref) {
			return "", ""
		}
		return dir, ""
	})
}

// isReady 职责：避免媒体请求阻塞正在启动的宿主；使用：只读资源；边界：未初始化直接拒绝。
func (s *ThemeService) isReady() bool {
	select {
	case <-s.ready:
		return core.GLOBAL.DB != nil
	default:
		return false
	}
}

// dropPreview 职责：清理单个会话暂存；使用：退出和撤销；边界：不修改已应用作品。
func (s *ThemeService) dropPreview() {
	s.reviewMu.Lock()
	defer s.reviewMu.Unlock()
	s.pending.Discard()
	s.pending = nil
}

// revoke 职责：注销或切服后立即撤销离线资格和受管入口；使用：账号清除回调；边界：不删除任何个人作品。
func (s *ThemeService) revoke() {
	s.pin(model.ThemePermit{}, false, "")
	if !s.isReady() {
		return
	}
	_ = core.GLOBAL.DB.Delete(&model.ThemePermit{}, 1).Error
	s.dropPreview()
	s.syncEntry(false)
}

// syncEntry 职责：协调受管理的程序入口；使用：主窗口在线核验与注销；边界：撤销时文件暂被占用将有限重试，不影响权限收回。
func (s *ThemeService) syncEntry(enabled bool) string {
	if s.designer || s.base == "" {
		return ""
	}
	err := entry.Sync(s.base, enabled)
	if err == nil {
		return ""
	}
	if !enabled {
		base := s.base
		go func() {
			for i := 0; i < 6; i++ {
				time.Sleep(time.Duration(i+1) * time.Second)
				s.mu.RLock()
				stop := s.pinned.Level >= 2
				s.mu.RUnlock()
				if stop || entry.Sync(base, false) == nil {
					return
				}
			}
		}()
	}
	return err.Error()
}
