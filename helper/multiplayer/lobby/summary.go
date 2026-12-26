package lobby

// 文件职责：复制公开房间摘要，合并大厅增量。
// 使用：控制器在接收列表、处理大厅事件和生成页面状态时调用。
// 边界：只处理协议数据，不持有控制器状态，不负责订阅和推送。

import (
	"slices"

	mpAPI "DysonSphereBox/apiDefinition/multiplayer"
)

// cloneRoomSummary 深拷贝单个房间摘要中的切片字段。
// 职责：隔离大厅缓存、事件合并与前端状态投影之间的 Ports 与 Members 切片；使用：CloneSummaries 和 Merge；边界：保留 nil 语义（兼容旧服务端未返回 members），不修改原始结构体。
func cloneRoomSummary(item mpAPI.RoomSummary) mpAPI.RoomSummary {
	item.Ports = slices.Clone(item.Ports)
	item.Members = slices.Clone(item.Members)
	return item
}

// CloneSummaries 深拷贝房间摘要列表。
// 职责：生成不共享底层切片的房间摘要列表副本；使用：刷新缓存与生成大厅投影；边界：入参为空时返回非 nil 空切片，保证前端 JSON 序列化为 [] 而非 null。
func CloneSummaries(list []mpAPI.RoomSummary) []mpAPI.RoomSummary {
	cloned := make([]mpAPI.RoomSummary, len(list))
	for i, item := range list {
		cloned[i] = cloneRoomSummary(item)
	}
	return cloned
}

// Merge 职责：按大厅事件原有顺序合并新增、移除和更新项；使用：控制器持锁时替换当前页和总数。
// 边界：新增按输入顺序置顶，已有行保留位置，删除优先于更新。总数至少为结果页长度。
// 逻辑流：索引原列表 => 逐项追加新房间并缓存旧房间的末次更新 => 过滤删除项并保留旧顺序。
func Merge(list []mpAPI.RoomSummary, total int, data mpAPI.LobbyChangeEvent) ([]mpAPI.RoomSummary, int) {
	existing := make(map[string]bool, len(list))
	for _, item := range list {
		existing[item.RoomID] = true
	}
	removed := make(map[string]bool, len(data.Removed))
	for _, id := range data.Removed {
		removed[id] = true
	}
	next := make([]mpAPI.RoomSummary, 0, len(list)+len(data.Upserted))
	updates := make(map[string]mpAPI.RoomSummary, len(data.Upserted))
	for _, item := range data.Upserted {
		// 判断基准始终是原列表，重复新增项仍分别计数，避免改变旧服务端事件的结果。
		if existing[item.RoomID] {
			updates[item.RoomID] = cloneRoomSummary(item)
			continue
		}
		next = append(next, cloneRoomSummary(item))
		total++
	}
	for _, item := range list {
		if removed[item.RoomID] {
			total--
			continue
		}
		if updated, ok := updates[item.RoomID]; ok {
			item = updated
		}
		next = append(next, item)
	}
	return next, max(total, len(next))
}
