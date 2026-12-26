package multiplayer

// 文件职责：装配联机依赖，持有跨会话共享的连接、房间和页面状态。
// 使用：Wails 服务通过 defaultController 取得单例，离线验证可通过 newController 注入替身。
// 边界：账号地址与凭据从同一快照获取，注册阶段不访问数据库或网络。状态写入受控制器锁保护。

import (
	"context"
	"strings"
	"sync"
	"time"

	mpAPI "DysonSphereBox/apiDefinition/multiplayer"
	mpConstant "DysonSphereBox/constant/multiplayer"
	"DysonSphereBox/core"
	"DysonSphereBox/helper/multiplayer/link"
	"DysonSphereBox/helper/multiplayer/p2p"
	accountHelper "DysonSphereBox/helper/system/account"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// options 是控制器的可注入依赖。
// 职责：隔离服务器地址、token、监听地址与状态推送；使用：生产依赖由 defaultController 装配，测试注入替身；边界：函数必须并发安全。
type options struct {
	// socketURL 只为没有提供原子拨号入口的替身保留，生产环境始终使用 dialTarget。
	socketURL func() (string, error)
	token     func() string
	// dialTarget 职责：原子捕获同一会话快照下的控制链路地址与 token；使用：runSession 拨号前优先调用；边界：为空时回退 socketURL 与 token 以兼容测试替身。
	dialTarget func() (string, string, error)
	// listenAddrs 非空时显式指定监听地址，默认仍由端口配置选择。
	listenAddrs []string
	emit        func(State)
	firewall    func() bool
	logDial     func(link.DialRecord)
	observe     func(ctx context.Context, h *p2p.Host, observers []string, timeout time.Duration) ([]p2p.Observation, []p2p.ObserverResult)
	// keepLoopback 仅供进程内验证保留回环候选，生产默认关闭。
	keepLoopback   bool
	clientVersion  string
	observeTimeout time.Duration
}

// 职责：维护单个联机控制器的运行状态；使用：连接循环、页面意图与服务端事件共享；边界：控制器锁在成员链路锁之前获取。
type controller struct {
	opts options

	mu         sync.Mutex
	revision   int64
	wantOnline bool
	// stopLoop 标识当前重连循环，防止旧循环覆盖新状态。
	stopLoop  chan struct{}
	connState string
	lastErr   int
	// lastMessage 职责：保留最近控制链路失败原因；使用：离线反馈；边界：写入前脱敏限长，新连接成功后清空。
	lastMessage string
	// notice 职责：保留最近房间管理原因；使用：回到大厅展示；边界：不驱动重连。
	notice         *NoticeView
	sess           *session
	lobby          LobbyView
	room           *roomState
	relayAdmission *RelayAdmissionView
	// pending 按意图名称计数，并发同名请求全部返回后才从投影移除。
	pending map[string]int
	// localBases 职责：按房间记住上次成功的本地端口起点；使用：重进同一房间时复用，避免游戏里的本地地址变化；边界：只在本进程内有效，最多保留 32 个房间。
	localBases map[string][]int
}

// 职责：补齐可替换的本机能力与默认超时；使用：单例初始化或内存验证；边界：只保存依赖，不发起拨号与观测。
func newController(opts options) *controller {
	if opts.observeTimeout <= 0 {
		opts.observeTimeout = 5 * time.Second
	}
	if opts.firewall == nil {
		opts.firewall = p2p.FirewallInboundAllowed
	}
	if opts.logDial == nil {
		opts.logDial = link.RecordDial
	}
	if opts.observe == nil {
		opts.observe = p2p.ObserveDetailed
	}
	return &controller{opts: opts, connState: mpConstant.ConnOffline, pending: map[string]int{},
		lobby: LobbyView{List: []mpAPI.RoomSummary{}}, localBases: map[string][]int{}}
}

// 职责：保存进程级控制器；使用：首次联机操作时延迟装配；边界：整个进程只注册一次账号清理回调。
var (
	// defaultControllerOnce 保护首次创建和账号回调注册。
	defaultControllerOnce sync.Once
	// defaultControllerRef 由所有 Wails 联机操作共享。
	defaultControllerRef *controller
)

// defaultController 返回进程内唯一的生产控制器。
// 职责：延迟创建并注册账号会话清除回调；使用：MultiplayerService 每个方法；边界：首次调用时才读取配置。
func defaultController() *controller {
	defaultControllerOnce.Do(func() {
		defaultControllerRef = newController(options{
			token: accountHelper.Token,
			dialTarget: func() (string, string, error) {
				baseURL, token := accountHelper.CurrentServerDialCredentials()
				socketURL, err := mpAPI.SocketURL(baseURL)
				if err != nil {
					return "", "", err
				}
				return socketURL, token, nil
			},
			emit: func(state State) {
				if core.GLOBAL.RuntimeContext != nil {
					runtime.EventsEmit(core.GLOBAL.RuntimeContext, mpConstant.StateEventName, state)
				}
			},
			clientVersion: strings.TrimPrefix(core.Version, "v"),
		})
		// 退出登录、401、切换服务器地址都会清除会话：控制链路必须随之主动断开
		accountHelper.OnSessionCleared(func() { go defaultControllerRef.disconnect() })
	})
	return defaultControllerRef
}
