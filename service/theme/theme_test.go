package theme

// 文件职责：以临时 SQLite、测试身份和本机 HTTP 服务走通主题服务。使用：go test ./service/theme。
// 边界：不读取便携目录、真实令牌或游戏数据；不启动桌面应用，不连接外部服务。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sponsor "DysonSphereBox/apiDefinition/sponsor"
	api "DysonSphereBox/apiDefinition/system"
	"DysonSphereBox/core"
	"DysonSphereBox/helper/system/account"
	"DysonSphereBox/helper/theme/access"
	"DysonSphereBox/helper/theme/entry"
	"DysonSphereBox/helper/theme/library"
	"DysonSphereBox/helper/theme/media"
	systemModel "DysonSphereBox/model/system"
	model "DysonSphereBox/model/theme"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// TestThemeWorkflow 职责：验证真实服务入口的授权、预览事务和离线边界；使用：顺序切换开发期测试身份；边界：只有本机模拟服务能收到临时身份。
func TestThemeWorkflow(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	base := t.TempDir()
	ctx := context.Background()
	var tier, user atomic.Int64
	var deferReply atomic.Bool
	received, resume := make(chan struct{}), make(chan struct{})
	user.Store(17)
	tier.Store(1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if tier.Load() == -2 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if tier.Load() < 0 {
			http.Error(w, "offline", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("x-token") != fmt.Sprintf("test-%d", user.Load()) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case api.APIURLGetUserInfo:
			fmt.Fprintf(w, `{"code":0,"msg":"ok","data":{"userInfo":{"ID":%d,"userName":"tester"}}}`, user.Load())
		case sponsor.PathVerify:
			subject, level := user.Load(), tier.Load()
			if deferReply.CompareAndSwap(true, false) {
				close(received)
				select {
				case <-resume:
				case <-r.Context().Done():
					return
				case <-time.After(10 * time.Second):
					return
				}
			}
			fmt.Fprintf(w, `{"code":0,"msg":"ok","data":{"userId":%d,"membership":{"state":"unlocked","isActive":true,"level":%d}}}`, subject, level)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	old := core.GLOBAL
	defer func() { core.GLOBAL = old }()
	path := filepath.Join(base, "test.db")
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	must(err)
	conn, err := db.DB()
	must(err)
	defer conn.Close()
	conn.SetMaxOpenConns(1)
	must(db.AutoMigrate(append((&model.ModelGroup{}).RegisterModels(), &systemModel.Config{})...))
	client, err := core.NewServerClient(server.URL)
	must(err)
	core.GLOBAL = &core.Global{DB: db, DBPath: path, ServerClient: client, RuntimeContext: ctx, Configure: core.InitConfigure()}
	must(core.GLOBAL.Configure.ServerAddress.Set(server.URL))
	must(core.GLOBAL.Configure.AccountToken.Set("test-17"))
	ready := make(chan struct{})
	close(ready)
	account.ConfigureSessionRuntime(ready, nil)
	must(account.ServerRequests().Loader.LoadAll(api.CurrentUserAPI, sponsor.VerifyAPI))
	// 不向进程全局重复登记注销钩子。重启时替换凭据访问器会作废验证代次。
	group := &ServiceGroup{ThemeService: ThemeService{base: base, ready: ready}}
	main := &group.ThemeService
	handler := group.Middleware(http.NotFoundHandler())
	checkMedia := func(session, ref, suffix string, want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, media.Prefix+session+"/"+ref+suffix, nil))
		if rec.Code != want {
			t.Fatalf("素材访问期望 %d，实际 %d", want, rec.Code)
		}
	}
	defer main.dropPreview()
	snapshot := func(verify bool) library.State { t.Helper(); st, e := main.GetState(verify); must(e); return st }
	verify := func() {
		t.Helper()
		s, e := account.SyncSession(ctx, true)
		must(e)
		if !s.Session.Verified {
			t.Fatalf("未完成本地测试账号核验：%s %s", s.Session.Status, s.Message)
		}
	}
	verify()
	first := snapshot(true)
	if first.Level != 1 || !first.Online || first.Session == "" {
		t.Fatalf("第一档未启用：%+v", first)
	}
	session := first.Session
	if _, err = main.PreviewBackground(session, "", 0, ""); !errors.Is(err, access.ErrChanged) {
		t.Fatalf("第一档错误获得快捷背景权限 %v", err)
	}
	if err = main.SaveDraft(session, media.RandomID(), 0, `{"version":1}`); err == nil {
		t.Fatal("盒子进程可以写设计器草稿")
	}
	if err = main.OpenDesigner(session, ""); err == nil {
		t.Fatal("第一档能够启动设计器")
	}
	// 预览使用暂存副本，不会在文件被选中或取消时改变正式作品。
	source := filepath.Join(base, "input")
	must(os.MkdirAll(filepath.Join(source, "assets"), 0700))
	img := filepath.Join(source, "assets", "星空.png")
	file, err := os.Create(img)
	must(err)
	must(png.Encode(file, image.NewRGBA(image.Rect(0, 0, 10, 10))))
	must(file.Close())
	config := filepath.Join(source, "theme.json")
	noButton := `{"version":1,"name":"无效顶部栏","titleBar":{"items":[{"type":"themes","hidden":true}]},"navigation":{"items":[{"id":"entry","title":"我的主题","action":"themes"}]}}`
	must(os.WriteFile(config, []byte(noButton), 0600))
	if _, e := main.PreviewImport(session, config, "", 0); e == nil || !strings.Contains(e.Error(), "顶部栏") {
		t.Fatalf("第一档未拦截隐藏了主题入口的配置 %v", e)
	}
	contents := `{"version":1,"name":"星空","background":{"source":"assets/星空.png"}}`
	must(os.WriteFile(config, []byte(contents), 0600))
	preview := func(target string, rev int64) library.Review {
		t.Helper()
		p, e := main.PreviewImport(session, config, target, rev)
		must(e)
		return p
	}
	p := preview("", 0)
	// 模拟预览快照损坏，确认操作必须再次校验，不能写入正式作品或切换当前界面。
	main.reviewMu.Lock()
	main.pending.Document["titleBar"] = map[string]any{"items": []any{}}
	main.reviewMu.Unlock()
	if _, e := main.ConfirmImport(session, p.Ticket); e == nil || !strings.Contains(e.Error(), "顶部栏") {
		t.Fatalf("确认应用没有复核顶部栏 %v", e)
	}
	main.CancelImport(session, p.Ticket)
	if s := snapshot(false); len(s.Works) != 0 || s.Applied != nil {
		t.Fatal("顶部栏校验失败时产生了作品或应用快照")
	}
	p = preview("", 0)
	if p.Ticket == "" || len(p.Missing) != 0 || strings.Contains(p.Content, "星空.png") || len(snapshot(false).Works) != 0 {
		t.Fatal("预览阶段错误提交或丢失媒体")
	}
	main.CancelImport(session, p.Ticket)
	if _, e := main.ConfirmImport(session, p.Ticket); e == nil {
		t.Fatal("已取消的票据被重用")
	}
	p = preview("", 0)
	// 角色与素材已校验，但「当前使用」的最后一步被中断。正式作品必须与应用快照一起回滚，
	// 预览和原始文件仍然可用，用户无需再次选择同一个文件。
	must(db.Exec(`CREATE TEMP TRIGGER abort_theme_insert BEFORE INSERT ON theme_selections
		BEGIN SELECT RAISE(ABORT, 'test interrupted selection'); END`).Error)
	if _, e := main.ConfirmImport(session, p.Ticket); e == nil || !strings.Contains(e.Error(), "test interrupted selection") {
		t.Fatalf("未捕获预期的应用写入中断：%v", e)
	}
	if interrupted := snapshot(false); interrupted.Applied != nil || len(interrupted.Works) != 0 || len(interrupted.Drafts) != 0 {
		t.Fatal("最后一步失败后留下了半份作品")
	}
	var doc struct{ Background struct{ Source string } }
	must(json.Unmarshal([]byte(p.Content), &doc))
	checkMedia(session, doc.Background.Source, "?preview="+p.Ticket, 200)
	must(db.Exec("DROP TRIGGER abort_theme_insert").Error)
	id, err := main.ConfirmImport(session, p.Ticket)
	must(err)
	if s := snapshot(false); s.Applied == nil || s.Applied.ID != id || len(s.Works) != 1 || !s.Works[0].Imported {
		t.Fatalf("未原子应用：%+v", s)
	}
	// 已存作品损坏时，应用失败也不能替换上一次可用的独立快照。
	must(db.Model(&model.ThemeWork{}).Where("id = ?", id).Update("document", noButton).Error)
	if _, e := main.Manage(session, "apply", id, "", 1); e == nil || !strings.Contains(e.Error(), "顶部栏") {
		t.Fatalf("切换主题没有复核顶部栏 %v", e)
	}
	if s := snapshot(false); s.Applied == nil || s.Applied.Content != p.Content {
		t.Fatal("切换损坏的主题覆盖了旧快照")
	}
	must(db.Model(&model.ThemeWork{}).Where("id = ?", id).Update("document", p.Content).Error)
	// 已有作品时替换在应用阶段失败，也不能修改原作品或提前留下新历史记录。
	replacement := preview(id, 1)
	must(db.Exec(`CREATE TEMP TRIGGER abort_theme_replace BEFORE UPDATE ON theme_selections
		BEGIN SELECT RAISE(ABORT, 'test interrupted replacement'); END`).Error)
	if _, e := main.ConfirmImport(session, replacement.Ticket); e == nil || !strings.Contains(e.Error(), "test interrupted replacement") {
		t.Fatalf("未捕获预期的作品更新中断：%v", e)
	}
	if old := snapshot(false); old.Applied == nil || old.Applied.ID != id || old.Applied.Revision != 1 || old.Applied.Content != p.Content ||
		len(old.Works) != 1 || old.Works[0].Revision != 1 {
		t.Fatal("替换中断后原作品或应用快照发生了变化")
	}
	if prior, e := main.ListHistory(session, id); e != nil || len(prior) != 0 {
		t.Fatalf("替换中断后产生多余历史版本：%v %v", prior, e)
	}
	must(db.Exec("DROP TRIGGER abort_theme_replace").Error)
	main.CancelImport(session, replacement.Ticket)
	must(db.Model(&model.ThemeSelection{}).Where("work_id = ?", id).Update("document", `{"version":1,"pages":[null]}`).Error)
	if damaged := snapshot(false); damaged.Applied != nil || len(damaged.Works) != 1 || !strings.Contains(damaged.Notice, "恢复官方") {
		t.Fatal("损坏的应用快照没有隔离")
	}
	_, err = main.Manage(session, "apply", id, "", 1)
	must(err)
	must(os.Remove(img))
	checkMedia(session, doc.Background.Source, "", 404)
	checkMedia(session, doc.Background.Source, "?preview="+p.Ticket, 404)
	checkMedia(session, doc.Background.Source, "?work="+id, 200)
	checkMedia(media.RandomID(), doc.Background.Source, "?work="+id, 404)
	userDir := media.Directory(base, access.Owner(client.BaseURL(), "17"))
	if _, e := os.Stat(filepath.Join(userDir, doc.Background.Source)); e != nil {
		t.Fatalf("源文件移走后副本丢失：%v", e)
	}
	p = preview(id, 1)
	if len(p.Missing) != 1 {
		t.Fatalf("缺失素材没有进入补选：%+v", p)
	}
	if _, e := main.ConfirmImport(session, p.Ticket); e == nil {
		t.Fatal("缺失素材错误提交")
	}
	main.CancelImport(session, p.Ticket)
	if s := snapshot(false); s.Applied.Revision != 1 {
		t.Fatal("失败的重新导入覆盖了原版本")
	}
	other, err := main.Manage(session, "copy", id, "副本", 1)
	must(err)
	if _, e := main.Manage(session, "rename", id, "冲突", 0); !errors.Is(e, library.ErrConflict) {
		t.Fatalf("过时修订未被拒绝：%v", e)
	}

	// 同一账号断网并重启。已有主题可查看、切换、恢复；新导入需要服务器确认。
	tier.Store(-1)
	core.GLOBAL.Configure = core.InitConfigure()
	// 首屏只读本地，不能依赖网络同步或向设计器发放临时权限。
	reopened := &ServiceGroup{ThemeService: ThemeService{ready: ready}}
	reopened.Start(ctx)
	defer reopened.Shutdown()
	restart := &reopened.ThemeService
	initial, err := restart.GetState(false)
	must(err)
	if initial.Online || initial.Session != session || initial.Applied == nil || initial.Applied.ID != id {
		t.Fatal("主窗在网络校验前未恢复已应用的主题")
	}
	offline, err := restart.GetState(true)
	must(err)
	if offline.Online || offline.Session != session || offline.Applied == nil || offline.Applied.ID != id {
		t.Fatal("离线重启未恢复原作品")
	}
	if err = restart.DeleteWorks(session, []library.DeleteTarget{{ID: other, Revision: 1}}); err == nil {
		t.Fatal("离线允许删除主题")
	}
	if _, err = restart.Manage(session, "apply", other, "", 1); err != nil {
		t.Fatal(err)
	}
	if _, err = restart.PreviewImport(session, config, "", 0); err == nil {
		t.Fatal("离线允许了新导入")
	}
	if _, err = restart.Manage(session, "reset", "", "", 0); err != nil {
		t.Fatal(err)
	}
	if _, err = restart.Manage(session, "apply", id, "", 1); err != nil {
		t.Fatal(err)
	}

	// 独立窗口必须再次在线验证。保存不切换，旧版本拒绝覆盖。
	tier.Store(2)
	verify()
	second := snapshot(true)
	if second.Level != 2 || second.Session != session {
		t.Fatalf("升级后主题作用域错误：%+v", second)
	}
	companion := &ThemeService{base: base, ready: ready, designer: true}
	companion.restoreLocalPermit()
	coldDesigner, err := companion.GetState(false)
	must(err)
	if coldDesigner.Session != "" || coldDesigner.Applied != nil || len(coldDesigner.Works) > 0 {
		t.Fatal("设计器未在线核验就读取了主题")
	}
	if _, err = companion.OpenWork(session, id, false); err == nil {
		t.Fatal("复制入口绕过二次验证")
	}
	studio, err := companion.GetState(true)
	must(err)
	if !studio.Designer || !studio.Online || studio.Level != 2 {
		t.Fatal("独立窗口没能核验第二档")
	}
	if e := companion.DeleteWorks(session, []library.DeleteTarget{{ID: other, Revision: 1}}); e == nil {
		t.Fatal("设计器允许直接删除正式作品")
	}
	const previousDraft = `{"version":1,"name":"已有草稿"}`
	must(companion.SaveDraft(session, id, 1, previousDraft))
	if e := companion.SaveDraft(session, id, 1, noButton); e == nil || !strings.Contains(e.Error(), "顶部栏") {
		t.Fatalf("暂存没有校验顶部栏 %v", e)
	}
	if _, e := companion.SaveDesign(session, id, 1, noButton); e == nil || !strings.Contains(e.Error(), "顶部栏") {
		t.Fatalf("保存没有校验顶部栏 %v", e)
	}
	if s := snapshot(false); len(s.Drafts) != 1 || s.Applied == nil || second.Applied == nil ||
		s.Applied.ID != id || s.Applied.Revision != 1 || s.Applied.Content != second.Applied.Content {
		t.Fatal("无效顶部栏改变了当前应用状态或草稿数")
	}
	if before, e := companion.OpenWork(session, id, true); e != nil || !strings.Contains(before.Content, "已有草稿") {
		t.Fatalf("无效顶部栏覆盖了已有草稿 %v", e)
	}
	edit := `{"version":1,"name":"设计器修改","titleBar":{"items":[{"type":"themes","align":"left","display":"both"}]}}`
	// 盒子停在重新导入预览时，设计器先保存。失效预览的图片不应落到正式目录。
	revised, err := os.Create(img)
	must(err)
	must(png.Encode(revised, image.NewRGBA(image.Rect(0, 0, 11, 9))))
	must(revised.Close())
	older := preview(id, 1)
	var staged struct{ Background struct{ Source string } }
	must(json.Unmarshal([]byte(older.Content), &staged))
	if staged.Background.Source == doc.Background.Source || staged.Background.Source == "" {
		t.Fatal("未准备新的背景素材")
	}
	must(companion.SaveDraft(session, id, 1, edit))
	saved, err := companion.SaveDesign(session, id, 1, edit)
	must(err)
	if saved.Revision != 2 {
		t.Fatal("保存未推进版本")
	}
	if _, e := main.ConfirmImport(session, older.Ticket); !errors.Is(e, library.ErrConflict) {
		t.Fatalf("未拦截修改前的预览：%v", e)
	}
	main.CancelImport(session, older.Ticket)
	if _, e := os.Stat(filepath.Join(userDir, staged.Background.Source)); !os.IsNotExist(e) {
		t.Fatal("过期预览在正式库遗留了副本")
	}
	if _, e := companion.SaveDesign(session, id, 1, edit); !errors.Is(e, library.ErrConflict) {
		t.Fatalf("并发旧版本覆盖：%v", e)
	}
	if s := snapshot(false); s.Applied.Revision != 1 || len(s.Drafts) != 0 {
		t.Fatal("设计器保存时不应应用或保留旧草稿")
	}
	history, err := main.ListHistory(session, id)
	must(err)
	if len(history) != 1 || history[0].Revision != 1 || history[0].Name != "星空" {
		t.Fatalf("原作品没有归档：%+v", history)
	}
	rev, err := main.PreviewRevision(session, id, 2, 1)
	must(err)
	checkMedia(session, doc.Background.Source, "?preview="+rev.Ticket, 200)
	if !strings.Contains(rev.Content, doc.Background.Source) {
		t.Fatal("恢复预览丢失原背景")
	}
	main.CancelImport(session, rev.Ticket)
	still, err := main.OpenWork(session, id, false)
	must(err)
	if still.Revision != 2 {
		t.Fatal("预览后没有保留原版本")
	}
	t.Run("同时打开两个窗口时快捷更换局部背景", func(t *testing.T) {
		pick := func(config bool) (string, error) {
			if config {
				t.Fatal("背景选择误用了配置文件筛选器")
			}
			return img, nil
		}
		main.picker, companion.picker = pick, pick
		defer func() { main.picker, companion.picker = nil, nil }()
		ref, e := companion.PickAsset(session)
		must(e)
		if ref != staged.Background.Source {
			t.Fatal("设计器和文件导入没有生成同一素材编号")
		}
		quickID := media.RandomID()
		content := fmt.Sprintf(`{"version":1,"name":"双页","background":{"source":%q,"opacity":0.45},"pages":[{"id":"first","title":"首页","style":{"backgroundOpacity":0.0,"color":"#FFFFFF"},"background":{"fit":"contain","source":%q,"poster":%q,"opacity":0,"brightness":0}},{"id":"second","title":"第二页","style":{"backgroundOpacity":0}}]}`,
			doc.Background.Source, doc.Background.Source, doc.Background.Source)
		_, e = companion.SaveDesign(session, quickID, 0, content)
		must(e)
		must(companion.SaveDraft(session, quickID, 1, strings.Replace(content, "双页", "原草稿", 1)))
		if _, e = main.PreviewBackground(session, quickID, 1, "unknown"); e == nil {
			t.Fatal("不存在的页面通过了更换背景检查")
		}
		view, e := main.PreviewBackground(session, quickID, 1, "first")
		must(e)
		if snapshot(false).Applied.ID == quickID {
			t.Fatal("选择文件后未等确认就应用了新背景")
		}
		checkMedia(session, ref, "?preview="+view.Ticket, 200)
		checkMedia(session, doc.Background.Source, "?preview="+view.Ticket, 200)
		var updated struct {
			Background struct {
				Source  string
				Opacity float64
			}
			Pages []struct {
				Style struct {
					Color             string
					BackgroundOpacity *float64
				}
				Background struct {
					Source, Poster, Fit string
					Opacity, Brightness *float64
				}
			}
		}
		must(json.Unmarshal([]byte(view.Content), &updated))
		bg := updated.Pages[0].Background
		if updated.Background.Source != doc.Background.Source || bg.Source != ref || bg.Poster != "" || bg.Fit != "contain" || updated.Pages[1].Background.Source != "" {
			t.Fatal("快捷更换影响其他页面或丢失排版")
		}
		if updated.Pages[0].Style.BackgroundOpacity != nil || bg.Brightness != nil || bg.Opacity != nil ||
			updated.Pages[0].Style.Color != "#FFFFFF" || updated.Pages[1].Style.BackgroundOpacity == nil || updated.Background.Opacity != 0.45 {
			t.Fatal("新壁纸不可见或错误修改了其他样式")
		}
		main.CancelImport(session, view.Ticket)
		unchanged, err := companion.OpenWork(session, quickID, false)
		must(err)
		if !strings.Contains(unchanged.Content, `"backgroundOpacity":0`) || unchanged.Revision != 1 {
			t.Fatal("取消快捷换图时修改了原作品")
		}
		view, e = main.PreviewBackground(session, quickID, 1, "first")
		must(e)
		_, e = main.ConfirmImport(session, view.Ticket)
		must(e)
		if s := snapshot(false); s.Applied.ID != quickID || s.Applied.Revision != 2 {
			t.Fatal("快捷背景确认后未应用")
		}
		old, e := companion.OpenWork(session, quickID, true)
		must(e)
		if old.Revision != 1 || !strings.Contains(old.Content, "原草稿") {
			t.Fatal("快捷操作覆盖了未保存的草稿")
		}
		if _, e = companion.SaveDesign(session, quickID, 1, old.Content); !errors.Is(e, library.ErrConflict) {
			t.Fatal("旧草稿覆盖了新背景")
		}
		_, e = main.Manage(session, "delete", quickID, "", 2)
		must(e)
		_, e = main.Manage(session, "apply", id, "", 2)
		must(e)
	})
	tier.Store(-1)
	must(companion.SaveDraft(session, id, 2, edit))
	if _, e := companion.SaveDesign(session, id, 2, edit); e == nil {
		t.Fatal("断网时仍可正式保存")
	}
	if _, e := (&ThemeService{base: base, ready: ready, designer: true}).GetState(true); e == nil {
		t.Fatal("断网时可新开设计器")
	}
	tier.Store(3)
	if snapshot(true).Level != 3 {
		t.Fatal("更高档位未继承")
	}
	tier.Store(1)
	if _, e := companion.GetState(true); !errors.Is(e, access.ErrChanged) {
		t.Fatalf("降档后设计器仍可用：%v", e)
	}
	if _, e := os.Stat(filepath.Join(base, entry.Name)); !os.IsNotExist(e) {
		t.Fatal("降档后入口没有撤回")
	}
	if s := snapshot(true); s.Level != 1 || s.Applied.ID != id {
		t.Fatal("降到第一档后无法继续使用当前主题")
	}
	if err := companion.SaveDraft(session, id, 2, edit); !errors.Is(err, access.ErrChanged) {
		t.Fatal("降档后普通草稿写入仍获准")
	}
	companion.lockDesigner()
	must(companion.SaveDraft(session, id, 2, edit))
	if err := companion.SaveDraft(session, id, 2, edit); !errors.Is(err, access.ErrChanged) {
		t.Fatal("已锁定的窗口重复提交离开时的草稿")
	}

	// 账号切换时不能读取上一账号的正式作品、草稿或复用票据。切回原账号仍可恢复。
	switchUser := func(subject int64) {
		t.Helper()
		main.revoke()
		user.Store(subject)
		core.GLOBAL.Configure = core.InitConfigure()
		must(core.GLOBAL.Configure.AccountToken.Set(fmt.Sprintf("test-%d", subject)))
		verify()
	}
	switchUser(28)
	another := snapshot(true)
	if another.Session == session || len(another.Works) != 0 || len(another.Drafts) != 0 || another.Applied != nil {
		t.Fatal("切换后混入旧主题")
	}
	if _, e := main.OpenWork(another.Session, id, false); e == nil {
		t.Fatal("跨账号读取成功")
	}
	if versions, e := main.ListHistory(another.Session, id); e != nil || len(versions) != 0 {
		t.Fatalf("跨账号历史隔离错误：%v %+v", e, versions)
	}
	if _, e := main.OpenWork(session, id, false); e == nil {
		t.Fatal("旧票据仍可用")
	}
	if _, err = main.Manage(another.Session, "create", "", "星空", 0); err != nil {
		t.Fatal(err)
	}
	// 同名主题按编号处理。检查另一个账号的编号、过期版本、未提示的草稿和使用状态都能挡住整批操作。
	a, e := main.Manage(another.Session, "create", "", "星空", 0)
	must(e)
	b, e := main.Manage(another.Session, "copy", a, "星空", 1)
	must(e)
	_, e = main.Manage(another.Session, "rename", b, "星空", 1)
	must(e)
	_, e = main.Manage(another.Session, "apply", b, "", 2)
	must(e)
	draft := model.ThemeDraft{ID: b, Owner: access.Owner(client.BaseURL(), "28"), Name: "星空", Revision: 2, Document: previousDraft}
	must(db.Create(&draft).Error)
	one := library.DeleteTarget{ID: a, Revision: 1}
	two := library.DeleteTarget{ID: b, Revision: 2, Current: true, DraftUpdated: draft.UpdatedAt}
	for _, invalid := range [][]library.DeleteTarget{
		nil, {one, one}, {one, {ID: id, Revision: 2}}, {one, {ID: "bad", Revision: 1}},
		{one, {ID: b, Revision: 1, Current: true, DraftUpdated: draft.UpdatedAt}},
		{one, {ID: b, Revision: 2, Current: true}}, {one, {ID: b, Revision: 2, DraftUpdated: draft.UpdatedAt}},
	} {
		if e = main.DeleteWorks(another.Session, invalid); e == nil {
			t.Fatalf("错误的删除请求通过了核验：%+v", invalid)
		}
	}
	if st := snapshot(false); len(st.Works) != 3 || st.Applied == nil || st.Applied.ID != b || len(st.Drafts) != 1 {
		t.Fatal("无效请求部分删除了主题")
	}
	// 模拟第二项的写入失败。第一项、使用状态、草稿和旧版本均应回滚。
	must(db.Exec("CREATE TRIGGER theme_delete_failure BEFORE DELETE ON theme_works WHEN OLD.id = '" + b + "' BEGIN SELECT RAISE(ABORT,'test'); END;").Error)
	if e = main.DeleteWorks(another.Session, []library.DeleteTarget{one, two}); e == nil {
		t.Fatal("写入失败却返回成功")
	}
	must(db.Exec("DROP TRIGGER theme_delete_failure").Error)
	if st := snapshot(false); len(st.Works) != 3 || st.Applied == nil || len(st.Drafts) != 1 {
		t.Fatal("删除失败未完整回滚")
	}
	if versions, e := main.ListHistory(another.Session, b); e != nil || len(versions) != 1 {
		t.Fatal("删除失败丢失了历史版本")
	}
	must(main.DeleteWorks(another.Session, []library.DeleteTarget{one, two}))
	if st := snapshot(false); len(st.Works) != 1 || st.Works[0].ID == a || st.Works[0].ID == b || st.Applied != nil || len(st.Drafts) != 0 {
		t.Fatal("批量删除未正确处理同名作品、草稿或当前应用快照")
	}
	if versions, e := main.ListHistory(another.Session, b); e != nil || len(versions) != 0 {
		t.Fatal("删除后仍有历史版本")
	}
	// 大集合拆成多段 SQL。后段修订不匹配时，前段仍须原样保留。
	{
		batch := make([]model.ThemeWork, 263)
		targets := make([]library.DeleteTarget, len(batch))
		for i := range batch {
			key := fmt.Sprintf("%032x", i+1)
			batch[i] = model.ThemeWork{ID: key, Owner: draft.Owner, Name: "批量测试", Revision: 1, Document: previousDraft}
			targets[i] = library.DeleteTarget{ID: key, Revision: 1}
		}
		must(db.CreateInBatches(batch, 80).Error)
		targets[len(targets)-1].Revision = 2
		if err = main.DeleteWorks(another.Session, targets); err == nil || len(snapshot(false).Works) != len(batch)+1 {
			t.Fatal("跨段版本冲突没有保留整批作品")
		}
		targets[len(targets)-1].Revision = 1
		must(main.DeleteWorks(another.Session, targets))
		if len(snapshot(false).Works) != 1 {
			t.Fatal("跨段删除影响了未勾选作品，或有选中作品残留")
		}
	}
	switchUser(17)
	back := snapshot(true)
	if len(back.Works) != 2 || len(back.Drafts) != 1 || back.Applied == nil || back.Applied.ID != id {
		t.Fatalf("原账号资料未保留：%+v", back)
	}
	rev, err = main.PreviewRevision(back.Session, id, 2, 1)
	must(err)
	_, err = main.ConfirmImport(back.Session, rev.Ticket)
	must(err)
	if applied := snapshot(false).Applied; applied.Revision != 3 || !strings.Contains(applied.Content, doc.Background.Source) {
		t.Fatalf("未将历史版本恢复为新修订：%+v", applied)
	}
	for i := int64(3); i < 16; i++ {
		_, err = main.Manage(back.Session, "rename", id, fmt.Sprintf("星空 %d", i), i)
		must(err)
	}
	history, err = main.ListHistory(back.Session, id)
	must(err)
	if len(history) != library.HistoryLimit || history[0].Revision != 15 {
		t.Fatalf("未正确裁剪历史版本：%+v", history)
	}
	owner := access.Owner(client.BaseURL(), "17")
	must(library.Reclaim(db, owner, userDir, time.Now().Add(8*24*time.Hour)))
	if _, e := os.Stat(filepath.Join(userDir, doc.Background.Source)); e != nil {
		t.Fatal("回收误删了仍被引用的素材")
	}
	_, err = main.Manage(back.Session, "delete", id, "", 16)
	must(err)
	// 同一图片仍由副本使用。删除原作品后，只允许副本自己的地址。
	checkMedia(back.Session, doc.Background.Source, "?work="+id, 404)
	checkMedia(back.Session, doc.Background.Source, "?work="+other, 200)
	_, err = main.Manage(back.Session, "delete", other, "", 1)
	must(err)
	checkMedia(back.Session, doc.Background.Source, "?work="+other, 404)
	must(library.Reclaim(db, owner, userDir, time.Now().Add(18*24*time.Hour)))
	if _, e := os.Stat(filepath.Join(userDir, doc.Background.Source)); !os.IsNotExist(e) {
		t.Fatal("无引用副本未回收")
	}
	tier.Store(0)
	if snapshot(true).Session != "" {
		t.Fatal("无赞助账号仍有权限")
	}

	// 旧设计器正在核验时本机登录改变。即使迟到的答复仍是第二档，也不能让旧进程取到数据。
	tier.Store(2)
	renewed := snapshot(true)
	delay := &ThemeService{base: base, ready: ready, designer: true}
	deferReply.Store(true)
	done := make(chan error, 1)
	go func() {
		_, err := delay.GetState(true)
		done <- err
	}()
	select {
	case <-received:
	case <-time.After(5 * time.Second):
		t.Fatal("未发起独立的在线核验请求")
	}
	must(core.GLOBAL.Configure.AccountToken.Set("test-25"))
	close(resume)
	if err = <-done; err == nil {
		t.Fatal("凭据变更后的迟到授权仍被接受")
	}
	if _, e := access.Current(db, renewed.Session, 1); !errors.Is(e, access.ErrChanged) {
		t.Fatal("切换凭据后仍可复用原登录")
	}
	switchUser(17)
	valid := snapshot(true)
	must(core.GLOBAL.Configure.ServerAddress.Set("http://127.0.0.1:12345"))
	foreign := &ThemeService{base: base, ready: ready}
	foreign.restoreLocalPermit()
	empty, err := foreign.GetState(false)
	must(err)
	if empty.Session != "" || empty.Applied != nil || len(empty.Works) > 0 {
		t.Fatal("换服后首屏读取了原服务器的主题")
	}
	if _, e := main.GetState(false); !errors.Is(e, access.ErrChanged) {
		t.Fatalf("切换服务器后沿用旧档位：%v", e)
	}
	must(core.GLOBAL.Configure.ServerAddress.Set(server.URL))
	tier.Store(-2)
	revoked := &ThemeService{base: base, ready: ready, designer: true}
	if _, e := revoked.GetState(true); e == nil {
		t.Fatal("明确返回 401 仍允许打开设计器")
	}
	if _, e := access.Current(db, valid.Session, 1); !errors.Is(e, access.ErrChanged) {
		t.Fatalf("明确的 401 未撤销离线资格：%v", e)
	}
	if _, e := os.Stat(filepath.Join(base, entry.Name)); !os.IsNotExist(e) {
		t.Fatal("明确的 401 未撤销设计器入口")
	}
}
