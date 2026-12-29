package multiplayer

// 文件职责：处理大厅与房间意图，维护在途请求状态和回执。
// 使用：Wails 服务将前端操作交给控制器，异步房间变化另走事件入口。
// 边界：沿用原请求码和错误数据，不在控制器锁内等待远端。

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	mpAPI "DysonSphereBox/apiDefinition/multiplayer"
	mpConstant "DysonSphereBox/constant/multiplayer"
	"DysonSphereBox/helper/multiplayer/lobby"
	"DysonSphereBox/helper/multiplayer/socket"
)

// 职责：校验在线与准入条件并转换意图回执；使用：所有控制请求共用；边界：等待回复时不持锁，开始和结束均推送在途状态。
func (c *controller) request(name string, opcode int, data any, out any) ActionResult {
	c.mu.Lock()
	sess := c.sess
	online := c.connState == mpConstant.ConnOnline
	if sess == nil || !online {
		c.mu.Unlock()
		return ActionResult{Code: mpConstant.CodeNotConnected, Msg: "控制链路未连接"}
	}
	if policy := sess.info.Policy; policy != nil && (!policy.AdmissionEnabled || policy.Maintenance) && (opcode == mpConstant.OpRoomCreate || opcode == mpConstant.OpRoomJoin) {
		c.mu.Unlock()
		return ActionResult{Code: mpConstant.CodeAdmissionPaused, Msg: policy.Message}
	}
	c.pending[name]++
	c.mu.Unlock()
	c.emit()
	defer func() {
		c.mu.Lock()
		if c.pending[name]--; c.pending[name] <= 0 {
			delete(c.pending, name)
		}
		c.mu.Unlock()
		c.emit()
	}()

	reply, err := sess.conn.Request(context.Background(), opcode, data)
	if err != nil {
		var local *socket.LocalError
		if errors.As(err, &local) {
			return ActionResult{Code: local.Code}
		}
		return ActionResult{Code: mpConstant.CodeDisconnected, Msg: err.Error()}
	}
	result := ActionResult{Code: reply.Code, Msg: reply.Msg}
	if reply.Code != 0 {
		result.Msg = socket.ReplyMessage(reply)
	}
	if reply.Code == 0 && out != nil {
		if err := json.Unmarshal(reply.Data, out); err == nil {
			result.Data = out
		}
	} else if opcode == mpConstant.OpRoomCreate && reply.Code == mpAPI.CodeBadRoomName {
		if detail := socket.RoomNameFailure(reply); detail != nil {
			result.Data = detail
		}
	} else if reply.Code != 0 && len(reply.Data) > 2 {
		result.Data = reply.Data
	}
	return result
}

// 职责：读取当前房间编号；使用：房间动作选择目标；边界：无房间返回空字符串。
func (c *controller) currentRoomID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.room == nil {
		return ""
	}
	return c.room.view.Snapshot.RoomID
}

// 职责：刷新大厅列表；使用：页面分页查询；边界：仅成功时替换缓存并隔离切片。
func (c *controller) lobbyList(req mpAPI.LobbyListRequest) ActionResult {
	var reply mpAPI.LobbyListReply
	result := c.request("lobbyList", mpConstant.OpLobbyList, req, &reply)
	if result.Code == 0 {
		c.mu.Lock()
		c.lobby.Total = reply.Total
		c.lobby.List = lobby.CloneSummaries(reply.List)
		c.mu.Unlock()
		c.emit()
	}
	return result
}

// lobbyPage 职责：读取独立列表；使用：单个控件有自己的查询条件时；边界：同一连接、同一协议和准入检查，不写入 c.lobby。
func (c *controller) lobbyPage(req mpAPI.LobbyListRequest) ActionResult {
	var reply mpAPI.LobbyListReply
	return c.request("lobbyPage", mpConstant.OpLobbyList, req, &reply)
}

// 职责：切换大厅订阅；使用：页面激活和停用；边界：仅订阅状态变化时补发投影。
func (c *controller) lobbyWatch(on bool) ActionResult {
	result := c.request("lobbyWatch", mpConstant.OpLobbyWatch, mpAPI.LobbyWatchRequest{On: on}, nil)
	if result.Code == 0 {
		c.mu.Lock()
		changed := c.lobby.Watching != on
		c.lobby.Watching = on
		c.mu.Unlock()
		// 说明：订阅态实际变化才推送；request() 两端的 emit 保留，pending/按钮态依赖它。
		if changed {
			c.emit()
		}
	}
	return result
}

// 职责：申请创建房间；使用：建房提交；边界：首次地址上报最多等待八秒，房间只由事件建立。
func (c *controller) createRoom(req mpAPI.RoomCreateRequest) ActionResult {
	c.mu.Lock()
	sess := c.sess
	c.mu.Unlock()
	if sess != nil {
		// 创建前需要至少上报过一次 peer.addrs（否则 20304），首次观测最多等 8 秒
		select {
		case <-sess.firstReport:
		case <-time.After(8 * time.Second):
		}
	}
	return c.request("createRoom", mpConstant.OpRoomCreate, req, nil)
}

// 职责：读取房间预览；使用：加入前核对目标；边界：只修剪房间标识和邀请码。
func (c *controller) resolveRoom(req mpAPI.RoomResolveRequest) ActionResult {
	req.RoomID, req.InviteCode = strings.TrimSpace(req.RoomID), strings.TrimSpace(req.InviteCode)
	var reply mpAPI.RoomResolveReply
	return c.request("resolveRoom", mpConstant.OpRoomResolve, req, &reply)
}

// 职责：提交加入意图；使用：玩家确认加入；边界：端口与链路由加入事件启动。
func (c *controller) joinRoom(req mpAPI.RoomJoinRequest) ActionResult {
	req.RoomID, req.InviteCode = strings.TrimSpace(req.RoomID), strings.TrimSpace(req.InviteCode)
	return c.request("joinRoom", mpConstant.OpRoomJoin, req, nil)
}

// 职责：为当前房间提交无附加参数的动作；使用：邀请、离开和关闭；边界：缺少房间时不发送。
func (c *controller) roomAction(name string, opcode int) ActionResult {
	roomID := c.currentRoomID()
	if roomID == "" {
		return ActionResult{Code: 20209, Msg: "不在房间中"}
	}
	return c.request(name, opcode, mpAPI.RoomIDRequest{RoomID: roomID}, nil)
}

// 职责：请求移除当前房间成员；使用：房主操作；边界：权限和提交结果由服务端裁决。
func (c *controller) kick(userID int64) ActionResult {
	roomID := c.currentRoomID()
	if roomID == "" {
		return ActionResult{Code: 20209, Msg: "不在房间中"}
	}
	return c.request("kick", mpConstant.OpRoomKick, mpAPI.RoomKickRequest{RoomID: roomID, UserID: userID}, nil)
}

// 职责：唤醒成员重试；使用：链路失败或容量提示上的操作；边界：不替换链路实例，不阻塞等待连接。
func (c *controller) retryLink() ActionResult {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.room == nil || c.room.link == nil {
		return ActionResult{Code: 20209, Msg: "当前没有成员链路"}
	}
	if c.relayAdmission != nil && c.relayAdmission.RoomID == c.room.view.Snapshot.RoomID {
		c.relayAdmission.Retrying = true
	}
	c.room.link.wakeUp()
	go c.emit()
	return ActionResult{}
}
