package task

// 文件职责：驱动任务进度、冲突和终态的发布及持久化。
// 使用：安装工作流在阶段变化、暂停、失败和提交后调用。
// 边界：运行进度只保存在内存；开始、暂停和失败写任务表。

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"DysonSphereBox/constant/logging"
	state "DysonSphereBox/constant/modDependence/install"
	"DysonSphereBox/core"
	"DysonSphereBox/core/diagnostics"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/installer/contract"
	"DysonSphereBox/helper/modDependence/installer/progresscalc"
	"DysonSphereBox/model/modDependence/installed"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"gorm.io/gorm"
)

// eventMu 职责：保证本地 Wails 发送顺序；使用：发布函数短时串行化发送；边界：不参与获取写入许可或数据库访问。
var eventMu sync.Mutex

// makeSnapshot 职责：生成标准 Wails 进度；使用：各种任务状态转换；边界：调用方填充具体下载数据及冲突证据。
func makeSnapshot(key, stage, status string, value state.State, percent int) contract.InstallProgressSnapshot {
	return contract.InstallProgressSnapshot{PackageKey: key, Stage: stage, Status: status, Message: status,
		State: string(value), Percent: progresscalc.Clamp(percent), UpdatedAt: time.Now()}
}

// stageLocked 职责：分配进度顺序并更新读取投影；使用：在 coordinator 锁内登记事件；边界：终态只清运行投影，按任务表读取失败和冲突。
func (run *Run) stageLocked(snapshot contract.InstallProgressSnapshot, running bool) uint64 {
	run.revision++
	run.lastStage = snapshot.Stage + ":" + snapshot.State
	if running {
		coordinator.latest = &snapshot
	} else {
		coordinator.latest = nil
		coordinator.generation++
	}
	return run.revision
}

// emit 职责：推送仍属于本次执行的最新快照；使用：运行态和终态发布；边界：较旧回调和已关闭任务的事件被跳过。
func (run *Run) emit(ticket uint64, snapshot contract.InstallProgressSnapshot) {
	eventMu.Lock()
	defer eventMu.Unlock()
	coordinator.Lock()
	current := coordinator.active == run && run.revision == ticket
	coordinator.Unlock()
	if ctx := core.GLOBAL.RuntimeContext; current && ctx != nil {
		runtime.EventsEmit(ctx, state.ProgressEventName, snapshot)
	}
}

// Progress 职责：发布最新运行进度；使用：下载及文件、登记事务内的步骤；边界：不借用 SQLite 连接，旧回调不覆盖清理或终态。
func (run *Run) Progress(stage, status string, percent int, current, total, speed int64) {
	coordinator.Lock()
	if coordinator.active != run || run.terminal || run.cleanupNotified {
		coordinator.Unlock()
		return
	}
	snapshot := makeSnapshot(run.key, stage, status, state.StateRunning, percent)
	snapshot.Current, snapshot.Total, snapshot.BytesPerSecond = current, total, speed
	ticket := run.stageLocked(snapshot, true)
	coordinator.Unlock()
	run.emit(ticket, snapshot)
}

// Fail 职责：发布失败或取消并保留任务证据；使用：工作流已清理文件后调用；边界：Start 前只发通知，原错误保留，持久化失败一并返回。
func (run *Run) Fail(err error) error {
	if err == nil {
		return nil
	}
	cancelled := errors.Is(err, fileops.ErrInstallCancelled) || errors.Is(err, context.Canceled)
	rollbackFailed := errors.Is(err, fileops.ErrRollbackFailed)
	status := "安装失败"
	if !run.cancellable {
		status = "卸载失败"
	}
	if rollbackFailed {
		status = "模组回滚失败，已保留恢复证据"
	} else if cancelled && !strings.Contains(err.Error(), "清理失败") &&
		!strings.Contains(err.Error(), "恢复失败") && !strings.Contains(err.Error(), "回滚失败") {
		status = "安装已取消"
	}
	stage := "failed"
	if !run.cancellable {
		stage = "uninstall"
	} else if status == "安装已取消" {
		stage = "cancelled"
	}
	snapshot := makeSnapshot(run.key, stage, status, state.StateFailed, 100)
	snapshot.ErrorMessage = diagnostics.CleanText(err.Error())
	if rollbackFailed && !strings.Contains(snapshot.ErrorMessage, "回滚失败") {
		snapshot.ErrorMessage = status + "：" + snapshot.ErrorMessage
	}
	snapshot.Message = snapshot.ErrorMessage
	coordinator.Lock()
	if coordinator.active != run || run.terminal {
		coordinator.Unlock()
		return err
	}
	run.terminal = true
	ticket := run.stageLocked(snapshot, false)
	db := run.db
	coordinator.Unlock()
	if db != nil {
		updated, persistErr := updateRun(db, run.id, ticket, snapshot, nil)
		if persistErr == nil && !updated {
			persistErr = errInactive
		}
		if persistErr != nil {
			detail := fmt.Errorf("保存模组任务失败状态失败: %w", persistErr)
			if status == "安装已取消" {
				detail = fmt.Errorf("取消清理失败: %w", detail)
				status = "取消清理失败"
				snapshot.Status, snapshot.Stage = status, "failed"
			}
			err = errors.Join(err, detail)
			snapshot.ErrorMessage += "\n" + diagnostics.CleanText(detail.Error())
			snapshot.Message = snapshot.ErrorMessage
		}
	}
	if run.ctx.Err() != nil && status != "安装已取消" {
		coordinator.Lock()
		run.cancelFailure = err
		coordinator.Unlock()
	}
	run.emit(ticket, snapshot)
	if cancelled || rollbackFailed {
		level := logging.Info
		if status != "安装已取消" {
			level = logging.Warn
		}
		run.record(status, level, snapshot, err)
	}
	return err
}

// Pause 职责：保存待确认的冲突和完整意图；使用：实际写入已暂停并回滚后；边界：只有持久化成功才返回 ConflictError，取消先到则允许上层收尾。
func (run *Run) Pause(intent Intent) error {
	conflict, err := checkedConflict(run.key, intent)
	if err != nil {
		return err
	}
	intent.Pack.Key, intent.Conflict = run.key, &conflict
	rootKey, err := validateIntent(intent)
	if err != nil {
		return err
	}
	coordinator.Lock()
	db, oldRoot := run.db, run.rootKey
	coordinator.Unlock()
	if db == nil || rootKey != oldRoot {
		return errors.New("安装冲突的目标根与已开始的任务不匹配")
	}
	if err := run.Seal(); err != nil {
		return err
	}
	snapshot := makeSnapshot(run.key, "conflict", "等待处理文件冲突", state.StateConflict, 100)
	snapshot.ErrorMessage, snapshot.Conflict = conflict.Message, &conflict
	coordinator.Lock()
	run.revision++
	revision := run.revision
	coordinator.Unlock()
	updated, err := updateRun(db, run.id, revision, snapshot, &intent)
	if err != nil {
		return fmt.Errorf("保存安装冲突失败: %w", err)
	}
	if !updated {
		return errInactive
	}
	coordinator.Lock()
	if coordinator.active != run || run.terminal {
		coordinator.Unlock()
		return errInactive
	}
	run.terminal = true
	ticket := run.stageLocked(snapshot, false)
	coordinator.Unlock()
	run.emit(ticket, snapshot)
	run.record("等待处理文件冲突", logging.Warn, snapshot, nil)
	return &ConflictError{Conflict: conflict}
}

// AbandonConflict 职责：删除指定包的待确认任务并通知前端；使用：显式终止或取消暂停的安装；边界：只删除冲突登记，损坏证据也可放弃。
func (run *Run) AbandonConflict(db *gorm.DB) error {
	if err := run.Seal(); err != nil {
		return err
	}
	result := db.Where("package_key = ? AND state = ?", run.key, state.StateConflict).Delete(&installed.ModInstallTask{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errNoInstall
	}
	snapshot := makeSnapshot(run.key, "abandoned", "已终止安装", state.StateFailed, 100)
	coordinator.Lock()
	run.terminal = true
	ticket := run.stageLocked(snapshot, false)
	coordinator.Unlock()
	run.emit(ticket, snapshot)
	return nil
}

// Done 职责：发布数据库提交后的完成事件；使用：安装、跳过或卸载已收尾时；边界：不修改任务表，成功清理由同一业务事务的 Forget 完成。
func (run *Run) Done(message string, uninstalled bool) {
	value := state.StateInstalled
	if uninstalled {
		value = state.StateUninstalled
	}
	snapshot := makeSnapshot(run.key, "done", message, value, 100)
	coordinator.Lock()
	if coordinator.active != run || run.terminal {
		coordinator.Unlock()
		return
	}
	run.terminal = true
	ticket := run.stageLocked(snapshot, false)
	coordinator.Unlock()
	run.emit(ticket, snapshot)
}

// notifyCleanup 职责：提示取消超时但清理仍在进行；使用：同次执行的取消等待超时后；边界：不写库，也不会为新任务发旧提示。
func (run *Run) notifyCleanup() {
	snapshot := makeSnapshot(run.key, "cleanup", "正在清理取消安装", state.StateRunning, 99)
	snapshot.Message = "用户取消安装，后台清理仍在进行"
	snapshot.ErrorMessage = snapshot.Message
	coordinator.Lock()
	if coordinator.active != run || run.terminal || run.cleanupNotified {
		coordinator.Unlock()
		return
	}
	run.cleanupNotified = true
	ticket := run.stageLocked(snapshot, true)
	coordinator.Unlock()
	run.emit(ticket, snapshot)
}
