package task

// 文件职责：统一模组写入许可、活跃任务、取消和退出等待。
// 使用：游戏目录写入方获取 Acquire，带进度的工作流使用 Begin 并在结束时 Close。
// 边界：状态锁内不读写 SQLite，也不执行文件操作。

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"DysonSphereBox/core/diagnostics"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/installer/contract"
	"DysonSphereBox/helper/modDependence/installer/shared"
	"gorm.io/gorm"
)

// 操作错误由任务入口和取消入口复用。职责：区分占用、关闭与不可取消；使用：写入入口和桌面提示；边界：拒绝时无状态副作用。
var (
	// ErrBusy 职责：表示写入许可已被占用；使用：Acquire 和 Begin；边界：不等待或影响当前持有者。
	ErrBusy = errors.New("另一个模组安装或卸载操作正在进行，请稍后重试")
	// ErrDraining 职责：表示应用正在退出；使用：拒绝新的写入；边界：已有持有者仍可清理和释放。
	ErrDraining = errors.New("应用正在退出，无法开始模组操作")
	// ErrConflictAbandoned 职责：兼容终止冲突的公开返回；使用：服务审计和前端反馈；边界：仅在冲突已删除后返回。
	ErrConflictAbandoned = errors.New("用户选择终止安装")
	// errInactive 职责：报告已失效的任务句柄；使用：运行动作拒绝过期调用；边界：不触及新任务。
	errInactive = errors.New("模组任务已结束")
	// errNoInstall 职责：兼容前端对无活跃安装的判断；使用：Cancel 查询失败；边界：不指代已存在的其他操作。
	errNoInstall = errors.New("当前没有正在安装的整合包")
)

// cancelWait 职责：规定取消清理的前台等待时间；使用：Cancel 和退出等待兜底；边界：超时不强制释放写入许可。
const cancelWait = 10 * time.Second

// lease 职责：代表一次独占写入许可；使用：释放时按指针确认持有者并通知等待者；边界：仅进程内有效。
type lease struct {
	done chan struct{}
}

// coordinator 职责：保护当前独占许可和活动快照；使用：所有公开运行态入口；边界：禁止在锁内执行外部调用或等待。
var coordinator = struct {
	sync.Mutex
	writer     *lease
	active     *Run
	latest     *contract.InstallProgressSnapshot
	draining   bool
	generation uint64
}{}

// Run 职责：持有一次任务的许可、取消和进度身份；使用：始终在取得句柄的工作流中关闭；边界：工作流顺序调用 Start、Pause、Fail、Done 和 Close，取消及进度可并发。
type Run struct {
	// 写入许可和上下文在 Begin 中确定，后续字段由 coordinator 保护。
	lease       *lease
	key         string
	action      string
	id          string
	ctx         context.Context
	cancel      context.CancelFunc
	cancellable bool
	begin       time.Time

	db              *gorm.DB
	rootKey         string
	starting        bool
	sealed          bool
	terminal        bool
	cleanupNotified bool
	revision        uint64
	lastStage       string
	// cancelFailure 保存取消后的实际收尾错误，取消入口在写入许可释放后读取。
	cancelFailure error
}

// takeLocked 职责：取得唯一写入许可；使用：在 coordinator 锁内调用；边界：占用或退出时不修改状态。
func takeLocked() (*lease, error) {
	if coordinator.draining {
		return nil, ErrDraining
	}
	if coordinator.writer != nil {
		return nil, ErrBusy
	}
	held := &lease{done: make(chan struct{})}
	coordinator.writer = held
	return held, nil
}

// releaseLocked 职责：解除指定许可并唤醒等待；使用：在 coordinator 锁内调用；边界：重复或过期释放不影响后续任务。
func releaseLocked(held *lease) {
	if coordinator.writer != held {
		return
	}
	coordinator.writer = nil
	close(held.done)
}

// Acquire 职责：串行化共享游戏根的写入；使用：BepInEx、本机模组、无安装任务的写入；边界：不支持重入，释放函数可重复调用。
func Acquire() (func(), error) {
	coordinator.Lock()
	held, err := takeLocked()
	coordinator.Unlock()
	if err != nil {
		return nil, err
	}
	return func() {
		coordinator.Lock()
		defer coordinator.Unlock()
		releaseLocked(held)
	}, nil
}

// Begin 职责：原子取得共享许可并注册一次模组任务；使用：在解析目标或继续冲突前调用；边界：获取失败不绑定进度、诊断或取消。
func Begin(key, action string, cancellable bool) (*Run, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, errors.New("模组任务缺少包标识")
	}
	coordinator.Lock()
	defer coordinator.Unlock()
	held, err := takeLocked()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	run := &Run{lease: held, key: key, action: action, id: diagnostics.NewID(), ctx: ctx, cancel: cancel,
		cancellable: cancellable, begin: time.Now()}
	coordinator.active = run
	coordinator.generation++
	return run, nil
}

// Context 职责：返回本次操作的取消信号；使用：网络和文件步骤；边界：只对应本句柄，取消错误由领域检查归一化。
func (run *Run) Context() context.Context { return run.ctx }

// Close 职责：注销活动任务、关闭上下文并释放许可；使用：Begin 成功后 defer；边界：不写数据库，重复关闭不影响后续任务。
func (run *Run) Close() {
	coordinator.Lock()
	defer coordinator.Unlock()
	if coordinator.active != run {
		return
	}
	run.cancel()
	coordinator.active = nil
	coordinator.latest = nil
	coordinator.generation++
	releaseLocked(run.lease)
}

// Seal 职责：在线性化点关闭取消入口；使用：提交事务回调开始时调用；边界：已取消则返回领域取消错误，仍持有原写入许可。
func (run *Run) Seal() error {
	coordinator.Lock()
	defer coordinator.Unlock()
	if coordinator.active != run || run.terminal {
		return errInactive
	}
	if run.ctx.Err() != nil {
		return fileops.ErrInstallCancelled
	}
	run.sealed = true
	return nil
}

// Cancel 职责：取消活动任务或放弃待确认的任务；使用：前端取消安装；边界：非可取消和已提交的活动操作保持原状。
func Cancel(key string) error {
	coordinator.Lock()
	run := coordinator.active
	if run == nil {
		coordinator.Unlock()
		return cancelPaused(key)
	}
	if run.key != strings.TrimSpace(key) || run.terminal {
		coordinator.Unlock()
		return errNoInstall
	}
	if !run.cancellable || run.sealed {
		coordinator.Unlock()
		return errors.New("当前模组操作已无法取消")
	}
	run.cancel()
	coordinator.Unlock()
	return waitForCancel(run, cancelWait)
}

// cancelPaused 职责：在没有活动安装时取消同包暂停任务；使用：Cancel；边界：独占许可防止同时继续，期间不读取游戏路径或触及恢复日志。
func cancelPaused(key string) error {
	if strings.TrimSpace(key) == "" {
		return errNoInstall
	}
	run, err := Begin(key, "取消待确认的模组安装", false)
	if err != nil {
		return err
	}
	defer run.Close()
	db, err := shared.RequireDatabase()
	if err != nil {
		return err
	}
	return run.AbandonConflict(db)
}

// waitForCancel 职责：等待本次执行实际释放；使用：取消入口；边界：超时检查同一运行身份，避免提示已经结束或新开的任务。
func waitForCancel(run *Run, timeout time.Duration) error {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-run.lease.done:
	case <-timer.C:
		run.notifyCleanup()
		select {
		case <-run.lease.done:
		default:
			return nil
		}
	}
	coordinator.Lock()
	defer coordinator.Unlock()
	return run.cancelFailure
}

// Drain 职责：停止接受写入并限时等待当前持有者；使用：应用退出时在关库前调用；边界：只取消仍可中止的任务，超时后写入许可仍由原持有者释放。
func Drain(ctx context.Context) error {
	coordinator.Lock()
	coordinator.draining = true
	held := coordinator.writer
	if run := coordinator.active; run != nil && run.cancellable && !run.sealed && !run.terminal {
		run.cancel()
	}
	coordinator.Unlock()
	if held == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, cancelWait)
	defer cancel()
	select {
	case <-held.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Reset 职责：清除进程内进度投影；使用：框架卸载清表提交后；边界：不会释放写入许可或撤销退出状态。
func Reset() {
	coordinator.Lock()
	defer coordinator.Unlock()
	coordinator.latest = nil
	coordinator.generation++
}
