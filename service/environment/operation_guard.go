package environment

// 文件职责：协调环境写操作与中断恢复的并发访问。
// 使用：登记操作时持读锁，恢复时尝试取得写锁。
// 边界：仅释放本进程持有的操作槽位，不等待在途操作退出。

import (
	"sync"
)

// environmentOperationCoordinator 协调进程内活跃的环境写操作与中断恢复清理。
// 职责：通过读写锁隔离在途写操作与恢复流程，并按 operationID 幂等追踪活跃操作，防止恢复流程误删运行中的 import-tmp/.dsbox 临时痕迹。
// 使用：由包级协调实例 activeEnvironmentOperations 在 recordEnvironmentOperationStart、finishEnvironmentOperation 与 RecoverInterruptedOperations 内部调用。
// 边界：只协调当前进程内的并发安全，不跨进程加锁，也不替代数据库事务。
type environmentOperationCoordinator struct {
	// rwMu 职责：活跃写操作持读锁、恢复清理持写锁；使用：acquireOperationSlot/releaseOperation/tryBeginRecovery；边界：恢复只用 TryLock，有在途操作时立即跳过而不阻塞调用方。
	rwMu sync.RWMutex
	// stateMu 职责：保护 activeIDs 并发读写；使用：bindOperation 与 releaseOperation 内部加锁；边界：持 stateMu 期间不执行 I/O 或阻塞等待 rwMu。
	stateMu sync.Mutex
	// activeIDs 职责：记录当前进程内已启动且未收尾的 operationID 集合；使用：保证每个操作只释放一次读锁，并防止恢复旧记录时误释放；边界：仅保存本进程登记的 ID。
	activeIDs map[uint]struct{}
}

// activeEnvironmentOperations 维护进程级环境写操作与恢复清理的并发守卫。
// 职责：跨 EnvironmentManagerService 实例共享活跃操作状态，避免 app.go 启动恢复与 Wails 服务调用互相脱节。
// 使用：operation.go 与 manager.go 内部通过其方法登记、释放活跃操作和尝试进入恢复阶段。
// 边界：只用于进程内同步，不保存持久化业务数据。
var activeEnvironmentOperations = &environmentOperationCoordinator{}

// acquireOperationSlot 为即将启动的环境写操作占用一个读锁槽位。
// 职责：确保写入操作启动与中断恢复互斥，避免在恢复清理临时目录期间同时创建新的临时文件或操作记录。
// 使用：recordEnvironmentOperationStart 在写入数据库记录前调用。
// 边界：调用方必须在失败分支调用 releaseOperationSlot，或成功后通过 bindOperation 交由 releaseOperation 释放。
func (coordinator *environmentOperationCoordinator) acquireOperationSlot() {
	coordinator.rwMu.RLock()
}

// releaseOperationSlot 释放尚未绑定 operationID 的读锁槽位。
// 职责：在 recordEnvironmentOperationStart 创建记录失败时回收已占用的读锁。
// 使用：recordEnvironmentOperationStart 的失败兜底 defer 调用。
// 边界：仅允许在 bindOperation 成功前调用一次。
func (coordinator *environmentOperationCoordinator) releaseOperationSlot() {
	coordinator.rwMu.RUnlock()
}

// bindOperation 将已占用的读锁槽位绑定到具体的 operationID。
// 职责：登记在途操作 ID，使后续 finishEnvironmentOperation 或异常退出 defer 能幂等释放读锁。
// 使用：recordEnvironmentOperationStart 写入 running 状态成功后调用。
// 边界：若同一 operationID 意外重复绑定，会释放多余读锁以防死锁。
func (coordinator *environmentOperationCoordinator) bindOperation(operationID uint) {
	if operationID == 0 {
		coordinator.rwMu.RUnlock()
		return
	}
	coordinator.stateMu.Lock()
	if coordinator.activeIDs == nil {
		coordinator.activeIDs = make(map[uint]struct{})
	}
	_, exists := coordinator.activeIDs[operationID]
	if !exists {
		coordinator.activeIDs[operationID] = struct{}{}
	}
	coordinator.stateMu.Unlock()
	if exists {
		coordinator.rwMu.RUnlock()
	}
}

// releaseOperation 幂等释放指定 operationID 对应的活跃操作读锁。
// 职责：在操作完成、失败或 panic 退出时注销活跃状态并归还读锁。
// 使用：finishEnvironmentOperation 及操作包装方法的 defer 调用。
// 边界：对于非本进程登记的旧 operationID（如恢复流程收尾历史记录）或重复调用，直接安全返回且不操作 rwMu。
func (coordinator *environmentOperationCoordinator) releaseOperation(operationID uint) {
	if operationID == 0 {
		return
	}
	coordinator.stateMu.Lock()
	_, exists := coordinator.activeIDs[operationID]
	if exists {
		delete(coordinator.activeIDs, operationID)
	}
	coordinator.stateMu.Unlock()
	if exists {
		coordinator.rwMu.RUnlock()
	}
}

// tryBeginRecovery 尝试以非阻塞方式独占恢复窗口。
// 职责：仅当进程内不存在活跃环境写操作且没有其它恢复正在执行时获取写锁，避免并发破坏在途操作。
// 使用：RecoverInterruptedOperations 和 ReconcileLocalResourceStates 在读写环境记录前调用。
// 边界：返回 false 时跳过本次恢复或对账，成功后须释放独占锁。
func (coordinator *environmentOperationCoordinator) tryBeginRecovery() (func(), bool) {
	if !coordinator.rwMu.TryLock() {
		return nil, false
	}
	return coordinator.rwMu.Unlock, true
}
