package theme

// 文件职责：把账号、赞助状态和独立窗口绑定到同一本机登录。使用：主窗、设计器、媒体和作品服务。边界：离线不授予导入或新建设计会话。

import (
	"context"
	"crypto/sha256"
	"errors"
	"time"

	"DysonSphereBox/core"
	"DysonSphereBox/core/request"
	"DysonSphereBox/helper/system/account"
	"DysonSphereBox/helper/theme/access"
	"DysonSphereBox/helper/theme/entry"
	"DysonSphereBox/helper/theme/library"
	"DysonSphereBox/helper/theme/media"
	"DysonSphereBox/helper/theme/spec"
	model "DysonSphereBox/model/theme"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"gorm.io/gorm"
)

// pin 职责：保存本进程实际通过的授权；使用：核验和撤销后；边界：不会改变持久化资格。
func (s *ThemeService) pin(g model.ThemePermit, online bool, notice string) {
	s.mu.Lock()
	if !s.locked {
		s.pinned, s.online, s.notice = g, online, notice
	}
	s.mu.Unlock()
}

// snapshot 职责：读取进程内的资格副本；使用：媒体与服务快速排除无效请求；边界：写操作还要核对数据库。
func (s *ThemeService) snapshot() (model.ThemePermit, bool, string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.locked {
		return model.ThemePermit{}, false, access.ErrChanged.Error()
	}
	return s.pinned, s.online, s.notice
}

// lockDesigner 职责：立即冻结旧授权，保留一次原账号草稿收尾；使用：本机登录或档位明确改变时；边界：已锁定的窗口不能重新核验为其他账号。
func (s *ThemeService) lockDesigner() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.locked {
		s.locked = true
		s.flushBy = time.Now().Add(5 * time.Second)
	}
}

// draftOwner 职责：核对暂存权限；使用：正常编辑和撤权后的最后一次暂存；边界：收尾只允许原进程、原账号、原票据，不读新登录的数据。
func (s *ThemeService) draftOwner(tx *gorm.DB, session string) (model.ThemePermit, error) {
	if !s.designer || session == "" {
		return model.ThemePermit{}, access.ErrChanged
	}
	s.mu.Lock()
	if s.locked && time.Now().Before(s.flushBy) && session == s.pinned.Session && s.pinned.Level >= 2 {
		s.flushBy = time.Time{}
		g := s.pinned
		s.mu.Unlock()
		return g, nil
	}
	s.mu.Unlock()
	return s.check(tx, session, 2)
}

// check 职责：核对本机登录和请求所属窗口；使用：读取或提交前；边界：独立设计器必须曾在本进程通过第二档在线核验。
func (s *ThemeService) check(tx *gorm.DB, session string, level int64) (model.ThemePermit, error) {
	g, _, _ := s.snapshot()
	if s.designer {
		level = max(level, 2)
	}
	if session == "" || session != g.Session || g.Level < level {
		return model.ThemePermit{}, access.ErrChanged
	}
	return access.Current(tx, session, level)
}

// recheck 职责：为新导入、打开设计器和正式保存执行在线复核；使用：调用前先传入当前主题会话票据；边界：离线只允许读取与切换。
func (s *ThemeService) recheck(session string, level int64) (model.ThemePermit, error) {
	if _, err := s.check(core.GLOBAL.DB, session, level); err != nil {
		return model.ThemePermit{}, err
	}
	if err := s.refresh(); err != nil {
		return model.ThemePermit{}, err
	}
	g, online, _ := s.snapshot()
	if g.Session != session || g.Level < level {
		return model.ThemePermit{}, access.ErrChanged
	}
	if !online {
		return model.ThemePermit{}, errors.New("请联网验证赞助档位后重试。断网时仍可切换已保存的主题")
	}
	return g, nil
}

// restoreLocalPermit 职责：在首屏读取前恢复主窗已有的本机资格；使用：数据库就绪后执行一次。
// 边界：只接受仍匹配本机登录、服务器和已知账号的票据。保持离线权限，设计器仍需独立在线核验。
func (s *ThemeService) restoreLocalPermit() {
	if s.designer || core.GLOBAL.DB == nil {
		return
	}
	state := account.SessionState()
	if !state.Ready || !state.Authenticated || state.NeedChangePassword {
		return
	}
	local, err := access.Current(core.GLOBAL.DB, "", 1)
	if err != nil || state.ServerKey != local.Server || (state.Verified && state.SubjectID != local.Subject) {
		return
	}
	s.pin(local, false, "当前未联网核验，可使用本机已保存的主题")
}

// refresh 职责：串行获取服务端有效档位并区分断网和明确拒绝；使用：登录、恢复、赞助成功、启动与主动操作；边界：不将会话令牌返回到前端。
// 逻辑流：1. 读取本机资格 => 2. 使用真实服务器核验 => 3. 拒绝旧登录结果 => 4. 同步窗口和入口。
func (s *ThemeService) refresh() error {
	s.verifyMu.Lock()
	defer s.verifyMu.Unlock()
	db := core.GLOBAL.DB
	if db == nil {
		return errors.New("主题库尚未就绪")
	}
	local, readErr := access.Current(db, "", 1)
	if readErr != nil && !errors.Is(readErr, access.ErrChanged) {
		return readErr
	}
	ctx := core.GLOBAL.RuntimeContext
	if ctx == nil {
		ctx = context.Background()
	}
	if s.designer {
		s.mu.RLock()
		locked := s.locked
		s.mu.RUnlock()
		if locked {
			return access.ErrChanged
		}
		previous, _, _ := s.snapshot()
		if local.Level < 2 || previous.Session != "" && previous.Session != local.Session {
			return access.ErrChanged
		}
		level, err := access.VerifyDesigner(ctx, db, local.Session)
		if err == nil && level < 2 || access.Denied(err) {
			if err != nil {
				level = 0
			}
			_ = db.Model(&model.ThemePermit{}).Where("id = 1 AND session = ?", local.Session).Update("level", level).Error
			if _, e := access.Current(db, "", 2); errors.Is(e, access.ErrChanged) {
				_ = entry.Sync(s.base, false)
			}
			return access.ErrChanged
		}
		if err != nil {
			if previous.Session == "" {
				return errors.New("无法联网核验设计器权益，请检查网络并重新打开")
			}
			s.pin(previous, false, "暂未连上服务器。已保留编辑现场，联网核验后可以保存作品")
			return nil
		}
		local.Level = level
		s.pin(local, true, "")
		return nil
	}
	state := account.SessionState()
	if !state.Authenticated || state.NeedChangePassword {
		s.revoke()
		return nil
	}
	if local.Session != "" && (state.ServerKey != local.Server || state.Verified && state.SubjectID != local.Subject) {
		s.revoke()
		local = model.ThemePermit{}
	}
	if !state.Verified {
		s.pin(local, false, "当前未联网核验，可使用本机已保存的主题")
		return nil
	}
	server, subject, token, level, err := access.VerifyMain(ctx)
	after := account.SessionState()
	if state.Generation != after.Generation || state.SubjectID != after.SubjectID {
		return access.ErrChanged
	}
	if d := request.Details(err); d != nil && d.Kind == request.Stale {
		return access.ErrChanged
	}
	if access.Denied(err) || err == nil && level < 1 {
		s.revoke()
		return nil
	}
	if err != nil {
		s.pin(local, false, "暂时无法核验赞助档位，已保留本机作品")
		return nil
	}
	var current model.ThemePermit
	err = db.Transaction(func(tx *gorm.DB) error {
		var e error
		current, e = access.Remember(tx, server, subject, token, level)
		return e
	})
	if err != nil {
		return err
	}
	before, wasOnline, _ := s.snapshot()
	if current.Session != before.Session {
		s.dropPreview()
	}
	// 本机票据可能已在首屏恢复，首次在线核验仍需清理过期素材。
	if !wasOnline || current.Session != before.Session {
		dir := media.Directory(s.base, current.Owner)
		media.CleanExpired(dir)
		_ = library.Reclaim(db, current.Owner, dir, time.Now())
	}
	s.pin(current, true, "")
	note := s.syncEntry(current.Level >= 2)
	if _, err = access.Current(db, current.Session, 1); err != nil {
		s.pin(model.ThemePermit{}, false, "")
		s.syncEntry(false)
		return err
	}
	if note != "" {
		s.pin(current, true, note)
	}
	return nil
}

// validateApplied 职责：拦截损坏或不兼容的本地应用快照；使用：读取后下发前；边界：不删除作品、历史、使用记录或修改文件。
func (s *ThemeService) validateApplied(state *library.State) {
	if state.Applied == nil {
		return
	}
	fingerprint := sha256.Sum256([]byte(state.Applied.Content))
	s.mu.RLock()
	ok := s.validated == fingerprint
	s.mu.RUnlock()
	if ok {
		return
	}
	if _, err := spec.Parse(state.Applied.Content); err != nil {
		state.Applied = nil
		state.Notice = "已恢复官方界面。上次应用的主题损坏或版本不兼容，请重新选择作品或恢复历史版本。"
		return
	}
	s.mu.Lock()
	s.validated = fingerprint
	s.mu.Unlock()
}

// GetState 职责：返回一次授权范围内的个人作品、草稿和当前快照；使用：两个宿主的启动与本地刷新；边界：离线回退不允许未验证的设计窗口读取。
func (s *ThemeService) GetState(verify bool) (library.State, error) {
	state := library.State{Designer: s.designer, Requested: s.requested, Works: []library.Summary{}, Drafts: []library.Summary{}}
	if s.ready == nil {
		return state, errors.New("主题服务尚未初始化")
	}
	<-s.ready
	if verify {
		if err := s.refresh(); err != nil {
			return state, err
		}
	}
	g, online, note := s.snapshot()
	state.Notice, state.Online = note, online
	if g.Session == "" {
		return state, nil
	}
	err := core.GLOBAL.DB.Transaction(func(tx *gorm.DB) error {
		grant, e := s.check(tx, g.Session, 1)
		if e != nil {
			return e
		}
		state.Session, state.Level = grant.Session, grant.Level
		return library.List(tx, grant.Owner, &state)
	})
	if err != nil {
		return library.State{}, err
	}
	s.validateApplied(&state)
	state.AppVersion = core.Version
	// 只在账号核验后读取显示偏好。留在事务外，避免占用 SQLite 的唯一连接。
	if s.designer && state.Level >= 2 {
		if mode, err := core.InitConfigUnit("System", "AppTheme").Get(); err == nil && (mode == "light" || mode == "dark") {
			state.AppTheme = mode
		}
		if params, err := core.InitConfigUnit("Home", "SphereSceneParams").Get(); err == nil && len(params) <= 8192 {
			state.SphereParams = params
		}
	}
	return state, nil
}

// OpenDesigner 职责：从盒内启动同版本独立设计器；使用：选择已有作品或传空串新建；边界：主窗不加载编辑功能。
func (s *ThemeService) OpenDesigner(session, id string) error {
	if s.designer || id != "" && !library.ID.MatchString(id) {
		return errors.New("无效的设计器启动请求")
	}
	g, err := s.recheck(session, 2)
	if err != nil {
		return err
	}
	if id != "" {
		if _, err = library.Read(core.GLOBAL.DB, g.Owner, id); err != nil {
			return err
		}
	}
	if err = entry.Launch(id); err != nil {
		return err
	}
	library.Record("designer", "打开独立主题设计器", id, 0)
	return nil
}

// watchDesigner 职责：主动发现退出、切号和降档；使用：独立进程运行期间；边界：不把临时断网或数据库忙当作注销。
func (s *ThemeService) watchDesigner(ctx context.Context, onLock func()) {
	timer := time.NewTicker(500 * time.Millisecond)
	defer timer.Stop()
	next := time.Now().Add(2 * time.Minute)
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		g, _, _ := s.snapshot()
		if g.Session == "" {
			continue
		}
		_, err := access.Current(core.GLOBAL.DB, g.Session, 2)
		if err == nil && time.Now().After(next) {
			next = time.Now().Add(2 * time.Minute)
			// 远程请求不能堵住下一次本机切号检查。
			go func() {
				if s.refresh() == nil && ctx.Err() == nil {
					_, online, notice := s.snapshot()
					runtime.EventsEmit(ctx, "theme:verification", online, notice)
				}
			}()
		}
		if errors.Is(err, access.ErrChanged) {
			s.lockDesigner()
			onLock()
			return
		}
	}
}
