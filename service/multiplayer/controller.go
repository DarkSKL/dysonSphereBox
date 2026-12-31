package multiplayer

// 文件职责：装配联机依赖，持有跨会话共享的连接、房间和页面状态。
// 使用：Wails 服务通过 defaultController 取得单例并订阅账号会话清理事件。
// 边界：账号地址与凭据从同一快照获取，注册阶段不访问数据库或网络。状态写入受控制器锁保护。

import (
	"strings"
	"sync"

	mpAPI "DysonSphereBox/apiDefinition/multiplayer"
	mpConstant "DysonSphereBox/constant/multiplayer"
	"DysonSphereBox/core"
	accountHelper "DysonSphereBox/helper/system/account"
)

// controller 职责：维护单个联机控制器的运行状态；使用：连接循环、页面意图与服务端事件共享；边界：控制器锁在成员链路锁之前获取。
type controller struct {
	// clientVersion 记录首次装配时的客户端版本，供后续控制链路握手使用。
	clientVersion string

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

// 职责：保存进程级控制器；使用：首次联机操作时延迟装配；边界：整个进程只注册一次账号清理回调。
var (
	// defaultControllerOnce 保护首次创建和账号回调注册。
	defaultControllerOnce sync.Once
	// defaultControllerRef 由所有 Wails 联机操作共享。
	defaultControllerRef *controller
)

// defaultController 返回进程内唯一的生产控制器。
// 职责：延迟创建并注册账号会话清除回调；使用：MultiplayerService 每个方法；边界：首次调用时只建内存状态，不发起拨号或观测。
func defaultController() *controller {
	defaultControllerOnce.Do(func() {
		defaultControllerRef = &controller{
			clientVersion: strings.TrimPrefix(core.Version, "v"),
			connState:     mpConstant.ConnOffline,
			pending:       map[string]int{},
			lobby:         LobbyView{List: []mpAPI.RoomSummary{}},
			localBases:    map[string][]int{},
		}
		// 退出登录、401、切换服务器地址都会清除会话：控制链路必须随之主动断开
		accountHelper.OnSessionCleared(func() { go defaultControllerRef.disconnect() })
	})
	return defaultControllerRef
}
