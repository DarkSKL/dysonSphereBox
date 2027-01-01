package multiplayer

// 文件职责：向 Wails 暴露联机操作与状态读取。
// 使用：联机页面通过已注册的 MultiplayerService 调用，状态通过原事件通道推送。
// 边界：仅转交意图和结果，注册时不读取账号、不建立控制链路。

import (
	mpAPI "DysonSphereBox/apiDefinition/multiplayer"
	mpConstant "DysonSphereBox/constant/multiplayer"
)

// MultiplayerService 提供联机意图方法。
// 职责：把前端意图转交控制器；使用：联机页面；边界：结果码 0 成功，变更类请求的状态变化经 multiplayer:state 推送。
type MultiplayerService struct{}

// Connect 建立并保持控制链路（幂等）。
// 职责：进入联机页面时调用；使用：前端 onMounted/onActivated；边界：未登录返回 code 7，离开页面不需要断开。
// @MCP:tool
// @MCP:name connect_multiplayer
// @MCP:group multiplayer
// @MCP:description 建立并保持联机控制链路；需用户已在界面登录账号，等待连接就绪后返回状态
// @MCP:displayName 连接联机服务
// @MCP:prompt 适用场景：当用户需要「连接联机服务」相关能力时使用。
// @MCP:prompt 使用规则：需要用户已在界面登录账号；连接未就绪或失败时如实反馈，不得声称已连接。
// @MCP:domain multiplayer
// @MCP:access write
// @MCP:destructive false
// @MCP:handler toolConnectMultiplayer
func (service *MultiplayerService) Connect() ActionResult { return defaultController().connect() }

// Disconnect 断开控制链路并停止自动重连。
// 职责：页面“断开”按钮；使用：前端；边界：在房间内时等同于离房/关房。
// @MCP:tool
// @MCP:name disconnect_multiplayer
// @MCP:group multiplayer
// @MCP:description 断开联机控制链路并停止自动重连
// @MCP:displayName 断开联机服务
// @MCP:prompt 适用场景：当用户需要「断开联机服务」相关能力时使用。
// @MCP:prompt 使用规则：执行前确认必要参数与前置条件；按真实执行回执反馈结果，失败时说明原因，未获成功回执不得宣称完成。
// @MCP:domain multiplayer
// @MCP:access write
// @MCP:destructive false
// @MCP:handler toolDisconnectMultiplayer
func (service *MultiplayerService) Disconnect() ActionResult { return defaultController().disconnect() }

// GetState 返回当前状态投影。
// 职责：页面挂载与激活时恢复状态；使用：前端；边界：只读。
// @MCP:tool
// @MCP:name get_multiplayer_state
// @MCP:group multiplayer
// @MCP:description 查询联机连接、账号、大厅、当前房间、成员、邀请码与本地端口状态摘要
// @MCP:displayName 查询联机状态
// @MCP:prompt 适用场景：当用户需要「查询联机状态」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolGetMultiplayerState
func (service *MultiplayerService) GetState() State { return defaultController().getState() }

// LobbyList 查询大厅。
// 职责：lobby.list；使用：大厅刷新；边界：结果同时写入投影 lobby。
// @MCP:tool
// @MCP:name list_lobby_rooms
// @MCP:group multiplayer
// @MCP:description 查询公开大厅房间列表
// @MCP:displayName 查询联机大厅
// @MCP:prompt 适用场景：当用户需要「查询联机大厅」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolListLobbyRooms
// @MCP:param keyword {"default":"","maxLength":100,"type":"string"}
// @MCP:param order {"default":"desc","enum":["asc","desc"],"type":"string"}
// @MCP:param page {"default":1,"minimum":1,"type":"integer"}
// @MCP:param pageSize {"default":10,"maximum":50,"minimum":1,"type":"integer"}
// @MCP:param sort {"default":"createdAt","enum":["createdAt","memberCount"],"type":"string"}
func (service *MultiplayerService) LobbyList(request mpAPI.LobbyListRequest) ActionResult {
	return defaultController().lobbyList(request)
}

// LobbyPage 读取单个大厅控件的查询结果。
// 职责：复用大厅分页协议；使用：筛选、排序或翻页；边界：只向发起者返回结果，不替换实时订阅的公共大厅列表。
func (service *MultiplayerService) LobbyPage(request mpAPI.LobbyListRequest) ActionResult {
	return defaultController().lobbyPage(request)
}

// LobbyWatch 订阅或取消订阅大厅变化。
// 职责：lobby.watch；使用：大厅区块激活/停用；边界：断线后由前端在重连成功时重新对齐订阅。
func (service *MultiplayerService) LobbyWatch(on bool) ActionResult {
	return defaultController().lobbyWatch(on)
}

// CreateRoom 创建房间。
// 职责：room.create；使用：创建表单；边界：等待首次地址上报完成后再发送，房间经 room.create after 进入投影。
// @MCP:tool
// @MCP:name create_room
// @MCP:group multiplayer
// @MCP:description 以当前账号创建联机房间并等待房间就绪；名称可省略自动生成，密码不会回显
// @MCP:displayName 创建联机房间
// @MCP:prompt 适用场景：当用户需要「创建联机房间」相关能力时使用。
// @MCP:prompt 使用规则：创建前确认房间名称、成员上限与端口等参数；密码不会回显，未获成功回执不得宣称房间已创建。
// @MCP:domain multiplayer
// @MCP:access write
// @MCP:destructive false
// @MCP:handler toolCreateRoom
// @MCP:param maxMembers {"default":8,"maximum":16,"minimum":2,"type":"integer"}
// @MCP:param name {"default":"","maxLength":32,"type":"string"}
// @MCP:param password {"default":"","maxLength":32,"type":"string"}
// @MCP:param ports {"default":[],"items":{"additionalProperties":false,"properties":{"count":{"default":1,"maximum":32,"minimum":1,"type":"integer"},"label":{"default":"","maxLength":16,"type":"string"},"port":{"maximum":65535,"minimum":1,"type":"integer"},"proto":{"enum":["tcp","udp","both"],"type":"string"}},"required":["proto","port"],"type":"object"},"maxItems":8,"type":"array"}
// @MCP:param visibility {"default":"public","enum":["public","private"],"type":"string"}
func (service *MultiplayerService) CreateRoom(request mpAPI.RoomCreateRequest) ActionResult {
	return defaultController().createRoom(request)
}

// ResolveRoom 预览房间。
// 职责：room.resolve；使用：加入前展示；边界：只读，不占名额。
// @MCP:tool
// @MCP:name resolve_room
// @MCP:group multiplayer
// @MCP:description 预览指定房间摘要与是否需要密码（roomId 与 inviteCode 二选一）
// @MCP:displayName 查询房间概要
// @MCP:prompt 适用场景：当用户需要「查询房间概要」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolResolveRoom
// @MCP:param inviteCode {"default":"","maxLength":64,"type":"string"}
// @MCP:param roomId {"default":"","maxLength":120,"type":"string"}
func (service *MultiplayerService) ResolveRoom(request mpAPI.RoomResolveRequest) ActionResult {
	return defaultController().resolveRoom(request)
}

// JoinRoom 加入房间。
// 职责：room.join；使用：加入表单；边界：成功后本地端口与链路经投影展示。
// @MCP:tool
// @MCP:name join_room
// @MCP:group multiplayer
// @MCP:description 通过房间 ID 或邀请码加入房间并等待本地房间状态就绪；密码不会回显
// @MCP:displayName 加入联机房间
// @MCP:prompt 适用场景：当用户需要「加入联机房间」相关能力时使用。
// @MCP:prompt 使用规则：加入前确认房间 ID 或邀请码；房间不存在或密码错误时如实反馈，不得虚构房间状态。
// @MCP:domain multiplayer
// @MCP:access write
// @MCP:destructive false
// @MCP:handler toolJoinRoom
// @MCP:param inviteCode {"default":"","maxLength":64,"type":"string"}
// @MCP:param password {"default":"","maxLength":32,"type":"string"}
// @MCP:param roomId {"default":"","maxLength":120,"type":"string"}
func (service *MultiplayerService) JoinRoom(request mpAPI.RoomJoinRequest) ActionResult {
	return defaultController().joinRoom(request)
}

// InviteRoom 生成邀请码。
// 职责：room.invite；使用：房主；边界：邀请码经 room.invite after 进入投影。
// @MCP:tool
// @MCP:name invite_room
// @MCP:group multiplayer
// @MCP:description 房主为当前房间生成邀请码并返回邀请码与链接
// @MCP:displayName 生成房间邀请
// @MCP:prompt 适用场景：当用户需要「生成房间邀请」相关能力时使用。
// @MCP:prompt 使用规则：执行前确认必要参数与前置条件；按真实执行回执反馈结果，失败时说明原因，未获成功回执不得宣称完成。
// @MCP:domain multiplayer
// @MCP:access write
// @MCP:destructive false
// @MCP:handler toolInviteRoom
func (service *MultiplayerService) InviteRoom() ActionResult {
	return defaultController().roomAction("invite", mpConstant.OpRoomInvite)
}

// LeaveRoom 退出房间。
// 职责：room.leave；使用：成员；边界：房主应使用 CloseRoom。
// @MCP:tool
// @MCP:name leave_room
// @MCP:group multiplayer
// @MCP:description 以成员身份退出当前房间
// @MCP:displayName 离开联机房间
// @MCP:prompt 适用场景：当用户需要「离开联机房间」相关能力时使用。
// @MCP:prompt 使用规则：执行前确认必要参数与前置条件；按真实执行回执反馈结果，失败时说明原因，未获成功回执不得宣称完成。
// @MCP:domain multiplayer
// @MCP:access write
// @MCP:destructive false
// @MCP:handler toolLeaveRoom
func (service *MultiplayerService) LeaveRoom() ActionResult {
	return defaultController().roomAction("leave", mpConstant.OpRoomLeave)
}

// CloseRoom 关闭房间。
// 职责：room.close；使用：房主；边界：成员调用由服务器拒绝。
// @MCP:tool
// @MCP:name close_room
// @MCP:group multiplayer
// @MCP:description 房主关闭当前房间并解散成员连接
// @MCP:displayName 关闭联机房间
// @MCP:prompt 适用场景：当用户需要「关闭联机房间」相关能力时使用。
// @MCP:prompt 使用规则：仅房主可执行；关闭房间会解散成员连接，须先确认用户意图。
// @MCP:domain multiplayer
// @MCP:access write
// @MCP:destructive true
// @MCP:handler toolCloseRoom
func (service *MultiplayerService) CloseRoom() ActionResult {
	return defaultController().roomAction("close", mpConstant.OpRoomClose)
}

// KickMember 踢出成员。
// 职责：room.kick；使用：房主；边界：被踢者不能再次加入本房间。
// @MCP:tool
// @MCP:name kick_member
// @MCP:group multiplayer
// @MCP:description 房主将指定 userId 的成员踢出当前房间
// @MCP:displayName 踢出房间成员
// @MCP:prompt 适用场景：当用户需要「踢出房间成员」相关能力时使用。
// @MCP:prompt 使用规则：仅房主可执行，执行前确认目标成员 userId；按真实回执说明是否成功。
// @MCP:domain multiplayer
// @MCP:access write
// @MCP:destructive true
// @MCP:handler toolKickMember
// @MCP:param userId {"minimum":1,"type":"integer"}
// @MCP:required userId
func (service *MultiplayerService) KickMember(userID int64) ActionResult {
	return defaultController().kick(userID)
}

// RetryLink 手动重试数据链路。
// 职责：唤醒 failed/reconnecting 的成员链路立即重试；使用：成员；边界：房主调用返回 20209。
// @MCP:tool
// @MCP:name retry_link
// @MCP:group multiplayer
// @MCP:description 成员手动重试当前房间的数据链路连接
// @MCP:displayName 重试联机链路
// @MCP:prompt 适用场景：当用户需要「重试联机链路」相关能力时使用。
// @MCP:prompt 使用规则：执行前确认必要参数与前置条件；按真实执行回执反馈结果，失败时说明原因，未获成功回执不得宣称完成。
// @MCP:domain multiplayer
// @MCP:access write
// @MCP:destructive false
// @MCP:handler toolRetryLink
func (service *MultiplayerService) RetryLink() ActionResult { return defaultController().retryLink() }
