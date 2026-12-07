package snapshot

// 文件职责：维护 V2 安装进度的进程内快照缓存和快照查询回退。
// 使用：event.Emit、event.RuntimeOnly 写入缓存，服务层 ListInstallProgressSnapshots 读取恢复页面临时状态。
// 边界：内存缓存只在当前进程有效；应用重启后的权威状态来自数据库 installed package 记录。

import (
	"sort"
	"strings"
	"sync"
	"time"

	installConstant "DysonSphereBox/constant/modDependence/install"
	"DysonSphereBox/helper/modDependence/installer/contract"
	"DysonSphereBox/helper/modDependence/installer/v2/progress/payload"
	v2Query "DysonSphereBox/helper/modDependence/installer/v2/query"
)

// store 职责：保存当前进程内最后一次安装进度快照。
// 使用：List 在合并持久化快照与运行时快照时读取，页面刷新后恢复运行时状态。
// 边界：仅进程内有效，应用重启后以数据库 installed package 记录为准。
var store = struct {
	sync.RWMutex
	// items 职责：按 packageKey 保存最后一次运行时进度快照；使用：Store 写入、Remove/Clear 清理、List 合并读取；边界：应用重启后丢失。
	items map[string]contract.InstallProgressSnapshot
}{
	items: make(map[string]contract.InstallProgressSnapshot),
}

// List 返回本地表与当前进程内仍需前端展示的安装进度快照。
// 职责：合并数据库持久化快照与内存 RuntimeOnly 运行时快照，并按 packageKey 去重。
// 使用：前端重新进入 Mod 页或资源页恢复安装、卸载、失败或冲突卡片状态时调用。
// 边界：只返回 running、failed 与 conflict；installed 和 uninstalled 由本地安装记录同步，不作为临时进度恢复。
// 逻辑流：1. 读取数据库持久化快照 => 2. 合并内存可恢复快照并按 packageKey 去重保留较新项 => 3. 按更新时间倒序返回。
func List() ([]contract.InstallProgressSnapshot, error) {
	persistedSnapshots, err := v2Query.ListPackageInstallProgressSnapshots()
	byKey := make(map[string]contract.InstallProgressSnapshot, len(persistedSnapshots))
	if err == nil {
		for _, item := range persistedSnapshots {
			if !isRestorableState(item.State) {
				continue
			}
			byKey[item.PackageKey] = item
		}
	}

	store.RLock()
	for key, item := range store.items {
		if !isRestorableState(item.State) {
			continue
		}
		existing, exists := byKey[key]
		if !exists || item.UpdatedAt.After(existing.UpdatedAt) {
			byKey[key] = item
		}
	}
	store.RUnlock()

	snapshots := make([]contract.InstallProgressSnapshot, 0, len(byKey))
	for _, item := range byKey {
		snapshots = append(snapshots, item)
	}
	sort.Slice(snapshots, func(i, j int) bool {
		return snapshots[i].UpdatedAt.After(snapshots[j].UpdatedAt)
	})
	return snapshots, err
}

// Store 保存当前进程内的最后一次安装进度快照。
// 职责：把运行时事件载荷转换为前端可查询的 InstallProgressSnapshot。
// 使用：event.Emit、event.RuntimeOnly 和中断恢复流程调用。
// 边界：只写内存 map，不持久化到 SQLite；应用重启后会丢失。
func Store(data payload.Payload) {
	store.Lock()
	defer store.Unlock()

	store.items[data.PackageKey] = contract.InstallProgressSnapshot{
		PackageKey:     data.PackageKey,
		Stage:          data.Stage,
		Status:         data.Status,
		Percent:        data.Percent,
		Current:        data.Current,
		Total:          data.Total,
		BytesPerSecond: data.BytesPerSecond,
		Message:        data.Message,
		State:          data.State,
		ErrorMessage:   data.ErrorMessage,
		Conflict:       data.Conflict,
		UpdatedAt:      time.Now(),
	}
}

// Remove 移除指定包在进程内的运行时进度快照。
// 职责：清理已恢复旧包或已终止会话的内存快照，避免 List 返回陈旧的 running 状态。
// 使用：会话失败清理恢复旧包后调用。
// 边界：只影响当前进程内存缓存，不修改数据库表。
func Remove(packageKey string) {
	packageKey = strings.TrimSpace(packageKey)
	if packageKey == "" {
		return
	}
	store.Lock()
	delete(store.items, packageKey)
	store.Unlock()
}

// Clear 清空当前进程内保存的全部安装进度快照。
// 职责：在 BepInEx 整体卸载并重置安装记录后同步释放残留的内存快照。
// 使用：BepInExService.Uninstall 完成安装表清理后调用。
// 边界：只清空内存 map，不修改数据库记录，不推送前端事件。
func Clear() {
	store.Lock()
	store.items = make(map[string]contract.InstallProgressSnapshot)
	store.Unlock()
}

// isRestorableState 判断快照状态是否需要返回给前端用于进度恢复。
// 职责：过滤掉 installed、uninstalled 等无需作为临时进度卡片恢复的终态。
// 使用：List 合并数据库快照与内存快照时调用。
// 边界：只判断已知可恢复状态常量，不校验状态迁移合法性。
func isRestorableState(state string) bool {
	return state == string(installConstant.StateRunning) ||
		state == string(installConstant.StateFailed) ||
		state == string(installConstant.StateConflict)
}
