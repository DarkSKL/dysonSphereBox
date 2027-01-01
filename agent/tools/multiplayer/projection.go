package multiplayer

// 文件职责：投影可见的房间与端口状态。使用：大厅、预览与房间操作。边界：不输出密码、凭据或完整业务对象。

import (
	"DysonSphereBox/agent/toolkit"
	mpAPI "DysonSphereBox/apiDefinition/multiplayer"
	"DysonSphereBox/helper/multiplayer/forward"
	svc "DysonSphereBox/service/multiplayer"
)

// roomSummaryMap 职责：转换大厅/预览房间摘要。
// 使用：list_lobby_rooms、resolve_room 与房间列表；边界：不包含任何地址。
func roomSummaryMap(room mpAPI.RoomSummary) map[string]any {
	return map[string]any{
		"roomId": room.RoomID, "name": room.Name,
		"hostNickname": room.HostNickname, "memberCount": room.MemberCount, "maxMembers": room.MaxMembers,
		"hasPassword": room.HasPassword,
		"ports":       portSummaries(room.Ports), "createdAtMs": room.CreatedAtMs,
	}
}

// summarizeRoomList 职责：转换房间摘要列表。
// 使用：大厅与状态投影摘要；边界：最多 limit 条，超出丢弃。
func summarizeRoomList(list []mpAPI.RoomSummary, limit int) []map[string]any {
	items, _ := toolkit.ClipSlice(list, limit, roomSummaryMap)
	return items
}

// roomStateSummary 职责：转换当前房间投影摘要。
// 使用：get_multiplayer_state 与房间操作返回；边界：不包含密码、成员地址；包含房主邀请码（用于分享）。
func roomStateSummary(state svc.State) map[string]any {
	if state.Room == nil {
		return nil
	}
	view := state.Room
	snapshot := view.Snapshot
	members := make([]map[string]any, 0, len(snapshot.Members))
	for _, member := range snapshot.Members {
		entry := map[string]any{"userId": member.UserID, "nickname": member.Nickname}
		if member.Link != nil {
			entry["linkState"] = member.Link.State
			entry["linkPath"] = member.Link.Path
			entry["rttMs"] = member.Link.RTTMs
			entry["linkError"] = member.Link.Error
		}
		members = append(members, entry)
	}
	result := map[string]any{
		"roomId": snapshot.RoomID, "name": snapshot.Name,
		"visibility": snapshot.Visibility, "hasPassword": snapshot.HasPassword,
		"maxMembers": snapshot.MaxMembers, "role": view.Role,
		"host": map[string]any{
			"userId": snapshot.Host.UserID, "nickname": snapshot.Host.Nickname,
		},
		"members": members, "memberCount": len(snapshot.Members) + 1,
		"ports": portSummaries(snapshot.Ports), "createdAtMs": snapshot.CreatedAtMs,
	}
	if len(state.LocalPorts) > 0 {
		result["localPorts"] = localPortSummaries(state.LocalPorts)
	}
	if view.Invite != nil {
		result["invite"] = map[string]any{
			"code": view.Invite.Code, "link": view.Invite.Link, "expiresAtMs": view.Invite.ExpiresAtMs,
		}
	}
	return result
}

// portSummaries 职责：转换端口声明列表。
// 使用：房间摘要；边界：保持协议、起点、数量与标签。
func portSummaries(ports []mpAPI.PortDecl) []map[string]any {
	items := make([]map[string]any, 0, len(ports))
	for _, port := range ports {
		items = append(items, map[string]any{"proto": port.Proto, "port": port.Port, "count": port.Count, "label": port.Label})
	}
	return items
}

// localPortSummaries 职责：转换成员本地端口列表。
// 使用：进房结果与状态摘要；边界：只提供 127.0.0.1 本地转发地址。
func localPortSummaries(ports []forward.LocalPort) []map[string]any {
	items := make([]map[string]any, 0, len(ports))
	for _, port := range ports {
		items = append(items, map[string]any{"label": port.Label, "proto": port.Proto, "address": port.Address})
	}
	return items
}

// linkSummaries 职责：转换数据链路摘要列表。
// 使用：联机工具返回；边界：最多 32 条，诊断文本截断到 200 字。
func linkSummaries(links []svc.LinkView) []map[string]any {
	items, _ := toolkit.ClipSlice(links, 32, func(link svc.LinkView) map[string]any {
		return map[string]any{"userId": link.UserID, "state": link.State, "path": link.Path, "ipFamily": link.IPFamily,
			"rttMs": link.RTTMs, "error": link.Error, "detail": toolkit.Shorten(link.Detail, 200)}
	})
	return items
}
