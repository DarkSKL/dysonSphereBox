package agent

// 文件职责：实现联机状态查询、大厅与房间预览、连接/断开、开房/进房/邀请/离房/关房/踢人/重试链路工具 Handler。
// 使用：只读工具默认注册，房间与连接写入工具在联机写入权限开启时注册；模型通过 MCP 驱动现有 MultiplayerService。
// 边界：不处理账号登录与服务器地址，不读取或记录 token、房间密码；异步结果通过轮询 GetState 等待投影变化。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	mpAPI "DysonSphereBox/apiDefinition/multiplayer"
	agentConstant "DysonSphereBox/constant/agent"
	mpConstant "DysonSphereBox/constant/multiplayer"
	agentToolkit "DysonSphereBox/helper/agent/toolkit"
	"DysonSphereBox/helper/multiplayer/forward"
	"DysonSphereBox/service/multiplayer"
)

// lobbyListArgs 职责：list_lobby_rooms 参数；使用：大厅分页查询；边界：pageSize 1～50。
type lobbyListArgs struct {
	// Page 职责：页码；使用：分页；边界：默认 1。
	Page int `json:"page"`
	// PageSize 职责：每页条数；使用：分页；边界：1～50，默认 10。
	PageSize int `json:"pageSize"`
	// Keyword 职责：房间名关键词；使用：搜索；边界：最长 100 字符。
	Keyword string `json:"keyword"`
	// Sort 职责：排序字段；使用：createdAt/memberCount；边界：默认 createdAt。
	Sort string `json:"sort"`
	// Order 职责：排序方向；使用：asc/desc；边界：默认 desc。
	Order string `json:"order"`
}

// resolveRoomArgs 职责：resolve_room 参数；使用：房间预览；边界：roomId 与 inviteCode 恰好一个非空。
type resolveRoomArgs struct {
	// RoomID 职责：房间 ID；使用：公开房间预览；边界：与 inviteCode 二选一。
	RoomID string `json:"roomId"`
	// InviteCode 职责：邀请码；使用：邀请预览；边界：与 roomId 二选一。
	InviteCode string `json:"inviteCode"`
}

// roomPortArg 职责：create_room 端口声明参数；使用：游戏端口转发；边界：最多 8 条。
type roomPortArg struct {
	// Proto 职责：协议；使用：tcp/udp/both；边界：小写。
	Proto string `json:"proto"`
	// Port 职责：游戏端口起点；使用：转发；边界：1～65535。
	Port int `json:"port"`
	// Count 职责：连续端口数；使用：转发；边界：1～32，默认 1。
	Count int `json:"count"`
	// Label 职责：显示标签；使用：本地端口展示；边界：最长 16 字符。
	Label string `json:"label"`
}

// createRoomArgs 职责：create_room 参数；使用：创建房间；边界：密码不落日志、不回显。
type createRoomArgs struct {
	// Name 职责：房间名；使用：创建；边界：为空自动生成，1～32 字符。
	Name string `json:"name"`
	// Visibility 职责：可见性；使用：public/private；边界：默认 public。
	Visibility string `json:"visibility"`
	// Password 职责：房间密码；使用：创建；边界：空表示无密码，否则 4～32 字符。
	Password string `json:"password"`
	// MaxMembers 职责：人数上限；使用：创建；边界：2 到服务端上限，默认 8。
	MaxMembers int `json:"maxMembers"`
	// Ports 职责：端口声明；使用：转发；边界：为空使用默认 tcp 8469。
	Ports []roomPortArg `json:"ports"`
}

// joinRoomArgs 职责：join_room 参数；使用：加入房间；边界：roomId 与 inviteCode 恰好一个非空。
type joinRoomArgs struct {
	// RoomID 职责：房间 ID；使用：公开房间加入；边界：与 inviteCode 二选一。
	RoomID string `json:"roomId"`
	// InviteCode 职责：邀请码；使用：邀请加入；边界：与 roomId 二选一。
	InviteCode string `json:"inviteCode"`
	// Password 职责：房间密码；使用：密码房间加入；边界：不回显、不记录。
	Password string `json:"password"`
}

// kickMemberArgs 职责：kick_member 参数；使用：房主踢出成员；边界：必须明确 userId。
type kickMemberArgs struct {
	// UserID 职责：被踢成员账户 ID；使用：KickMember；边界：必须为正整数。
	UserID int64 `json:"userId"`
}

// multiplayerToolSpecs 返回联机只读与写入工具规格。
// 使用：allToolSpecs 汇总；边界：写入工具在联机写入权限关闭时不注册。
func (s *AgentService) multiplayerToolSpecs() []toolSpec {
	empty := agentToolkit.Schema(map[string]any{})
	roomTargetSchema := map[string]any{
		"roomId":     map[string]any{"type": "string", "maxLength": 120},
		"inviteCode": map[string]any{"type": "string", "maxLength": 64},
	}
	return []toolSpec{
		s.readOnlySpec("get_multiplayer_state", "查询联机连接、账号、大厅、当前房间、成员、邀请码与本地端口状态摘要", empty, s.toolGetMultiplayerState),
		s.readOnlySpec("list_lobby_rooms", "查询公开大厅房间列表", agentToolkit.Schema(map[string]any{
			"page":     map[string]any{"type": "integer", "minimum": 1, "default": 1},
			"pageSize": map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "default": 10},
			"keyword":  map[string]any{"type": "string", "maxLength": 100},
			"sort":     map[string]any{"type": "string", "enum": []string{"createdAt", "memberCount"}, "default": "createdAt"},
			"order":    map[string]any{"type": "string", "enum": []string{"asc", "desc"}, "default": "desc"},
		}), s.toolListLobbyRooms),
		s.readOnlySpec("resolve_room", "预览指定房间摘要与是否需要密码（roomId 与 inviteCode 二选一）", agentToolkit.Schema(map[string]any{
			"roomId":     map[string]any{"type": "string", "maxLength": 120},
			"inviteCode": map[string]any{"type": "string", "maxLength": 64},
		}), s.toolResolveRoom),
		s.writeSpec("connect_multiplayer", "建立并保持联机控制链路；需用户已在界面登录账号，等待连接就绪后返回状态", agentConstant.DomainMultiplayer, false, empty, s.toolConnectMultiplayer),
		s.writeSpec("disconnect_multiplayer", "断开联机控制链路并停止自动重连", agentConstant.DomainMultiplayer, false, empty, s.toolDisconnectMultiplayer),
		s.writeSpec("create_room", "以当前账号创建联机房间并等待房间就绪；名称可省略自动生成，密码不会回显", agentConstant.DomainMultiplayer, false, agentToolkit.Schema(map[string]any{
			"name":       map[string]any{"type": "string", "maxLength": 32},
			"visibility": map[string]any{"type": "string", "enum": []string{"public", "private"}, "default": "public"},
			"password":   map[string]any{"type": "string", "maxLength": 32},
			"maxMembers": map[string]any{"type": "integer", "minimum": 2, "maximum": 16, "default": 8},
			"ports": map[string]any{
				"type": "array", "maxItems": 8,
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"proto": map[string]any{"type": "string", "enum": []string{"tcp", "udp", "both"}},
						"port":  map[string]any{"type": "integer", "minimum": 1, "maximum": 65535},
						"count": map[string]any{"type": "integer", "minimum": 1, "maximum": 32, "default": 1},
						"label": map[string]any{"type": "string", "maxLength": 16},
					},
					"required":             []string{"proto", "port"},
					"additionalProperties": false,
				},
			},
		}), s.toolCreateRoom),
		s.writeSpec("join_room", "通过房间 ID 或邀请码加入房间并等待本地房间状态就绪；密码不会回显", agentConstant.DomainMultiplayer, false, agentToolkit.Schema(map[string]any{
			"roomId":     roomTargetSchema["roomId"],
			"inviteCode": roomTargetSchema["inviteCode"],
			"password":   map[string]any{"type": "string", "maxLength": 32},
		}), s.toolJoinRoom),
		s.writeSpec("invite_room", "房主为当前房间生成邀请码并返回邀请码与链接", agentConstant.DomainMultiplayer, false, empty, s.toolInviteRoom),
		s.writeSpec("leave_room", "以成员身份退出当前房间", agentConstant.DomainMultiplayer, false, empty, s.toolLeaveRoom),
		s.writeSpec("close_room", "房主关闭当前房间并解散成员连接", agentConstant.DomainMultiplayer, true, empty, s.toolCloseRoom),
		s.writeSpec("kick_member", "房主将指定 userId 的成员踢出当前房间", agentConstant.DomainMultiplayer, true, agentToolkit.Schema(map[string]any{
			"userId": map[string]any{"type": "integer", "minimum": 1},
		}, "userId"), s.toolKickMember),
		s.writeSpec("retry_link", "成员手动重试当前房间的数据链路连接", agentConstant.DomainMultiplayer, false, empty, s.toolRetryLink),
	}
}

// requireMultiplayerService 检查联机服务依赖。
// 使用：全部联机工具入口；边界：不检查登录态，由具体工具处理。
func (s *AgentService) requireMultiplayerService() error {
	if s.Deps.Multiplayer == nil {
		return errors.New("联机服务不可用")
	}
	return nil
}

// requireMultiplayerWrite 检查联机写入权限与服务依赖。
// 使用：联机写入工具入口；边界：Handler 二次校验权限开关。
func (s *AgentService) requireMultiplayerWrite() error {
	if !s.allowDomain(agentConstant.DomainMultiplayer) {
		return errors.New("联机写入工具未启用")
	}
	return s.requireMultiplayerService()
}

// toolGetMultiplayerState 返回联机状态投影摘要。
// 使用：get_multiplayer_state；边界：不返回 token、成员地址或网络私密信息完整列表。
func (s *AgentService) toolGetMultiplayerState(ctx context.Context, args json.RawMessage) (any, error) {
	if err := agentToolkit.Decode(args, &emptyArgs{}); err != nil {
		return nil, err
	}
	if err := s.requireMultiplayerService(); err != nil {
		return nil, err
	}
	state := s.Deps.Multiplayer.GetState()
	result := map[string]any{
		"connection": connectionSummary(state),
		"account": map[string]any{
			"loggedIn": state.Account.LoggedIn, "userId": state.Account.UserID, "nickname": state.Account.Nickname,
		},
		"lobby": map[string]any{
			"watching": state.Lobby.Watching, "total": state.Lobby.Total,
			"items": summarizeRoomList(state.Lobby.List, 20),
		},
		"pending": append([]string{}, state.Pending...),
	}
	if state.Room != nil {
		result["room"] = roomStateSummary(state)
	}
	if len(state.Links) > 0 {
		result["links"] = linkSummaries(state.Links)
	}
	if state.Notice != nil {
		result["notice"] = map[string]any{"code": state.Notice.Code, "message": state.Notice.Message}
	}
	if state.RelayAdmission != nil {
		result["relayAdmission"] = map[string]any{
			"stage": state.RelayAdmission.Stage, "status": state.RelayAdmission.Status,
			"errorCode": state.RelayAdmission.ErrorCode, "retrying": state.RelayAdmission.Retrying,
		}
	}
	return result, nil
}

// toolListLobbyRooms 查询公开大厅房间。
// 使用：list_lobby_rooms；边界：控制链路未连接时返回明确中文错误；不自动连接。
func (s *AgentService) toolListLobbyRooms(ctx context.Context, args json.RawMessage) (any, error) {
	var input lobbyListArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	if err := s.requireMultiplayerService(); err != nil {
		return nil, err
	}
	if input.Page == 0 {
		input.Page = 1
	}
	if input.PageSize == 0 {
		input.PageSize = 10
	}
	if input.Page < 1 {
		return nil, errors.New("page 必须大于等于 1")
	}
	if input.PageSize < 1 || input.PageSize > 50 {
		return nil, errors.New("pageSize 必须在 1 到 50 之间")
	}
	sort := strings.TrimSpace(input.Sort)
	if sort == "" {
		sort = "createdAt"
	}
	if sort != "createdAt" && sort != "memberCount" {
		return nil, errors.New("sort 只能为 createdAt 或 memberCount")
	}
	order := strings.ToLower(strings.TrimSpace(input.Order))
	if order == "" {
		order = "desc"
	}
	if order != "asc" && order != "desc" {
		return nil, errors.New("order 只能为 asc 或 desc")
	}
	keyword := strings.TrimSpace(input.Keyword)
	if len([]rune(keyword)) > 100 {
		return nil, errors.New("keyword 不能超过 100 字符")
	}
	result := s.Deps.Multiplayer.LobbyList(mpAPI.LobbyListRequest{
		Page: input.Page, PageSize: input.PageSize, Keyword: keyword, Sort: sort, Order: order,
	})
	if err := multiplayerActionError("查询大厅", result); err != nil {
		return nil, err
	}
	reply := lobbyReplyFromData(result.Data)
	if reply == nil {
		return nil, errors.New("大厅查询未返回房间列表")
	}
	return map[string]any{
		"items":     summarizeRoomList(reply.List, 50),
		"total":     reply.Total,
		"page":      input.Page,
		"pageSize":  input.PageSize,
		"truncated": reply.Total > input.Page*input.PageSize,
	}, nil
}

// toolResolveRoom 预览指定房间。
// 使用：resolve_room；边界：roomId 与 inviteCode 必须且只能提供一个。
func (s *AgentService) toolResolveRoom(ctx context.Context, args json.RawMessage) (any, error) {
	var input resolveRoomArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	roomID, inviteCode := strings.TrimSpace(input.RoomID), strings.TrimSpace(input.InviteCode)
	if (roomID == "") == (inviteCode == "") {
		return nil, errors.New("roomId 与 inviteCode 必须且只能提供一个")
	}
	if err := s.requireMultiplayerService(); err != nil {
		return nil, err
	}
	result := s.Deps.Multiplayer.ResolveRoom(mpAPI.RoomResolveRequest{RoomID: roomID, InviteCode: inviteCode})
	if err := multiplayerActionError("预览房间", result); err != nil {
		return nil, err
	}
	reply := roomResolveReplyFromData(result.Data)
	if reply == nil {
		return nil, errors.New("房间预览未返回数据")
	}
	return map[string]any{"room": roomSummaryMap(reply.Room), "needPassword": reply.NeedPassword}, nil
}

// toolConnectMultiplayer 建立联机控制链路并等待在线。
// 使用：connect_multiplayer；边界：未登录要求先在界面登录；连接失败返回服务端原因。
func (s *AgentService) toolConnectMultiplayer(ctx context.Context, args json.RawMessage) (any, error) {
	if err := s.requireMultiplayerWrite(); err != nil {
		return nil, err
	}
	if err := agentToolkit.Decode(args, &emptyArgs{}); err != nil {
		return nil, err
	}
	if state := s.Deps.Multiplayer.GetState(); !state.Account.LoggedIn {
		return nil, errors.New("请先在界面登录账号，再使用联机连接")
	}
	result := s.Deps.Multiplayer.Connect()
	if err := multiplayerActionError("连接联机", result); err != nil {
		return nil, err
	}
	state, err := s.waitMultiplayerState(ctx, 20*time.Second, func(current multiplayer.State) (bool, error) {
		switch current.Connection.State {
		case mpConstant.ConnOnline:
			return true, nil
		case mpConstant.ConnOffline:
			if current.Connection.LastErrorCode != 0 || strings.TrimSpace(current.Connection.LastErrorMessage) != "" {
				return false, connectionStateError(current)
			}
		}
		return false, nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"connected":  true,
		"connection": connectionSummary(state),
		"account": map[string]any{
			"userId": state.Account.UserID, "nickname": state.Account.Nickname,
		},
	}, nil
}

// toolDisconnectMultiplayer 断开联机控制链路。
// 使用：disconnect_multiplayer；边界：幂等；等待离线但超时不视为失败。
func (s *AgentService) toolDisconnectMultiplayer(ctx context.Context, args json.RawMessage) (any, error) {
	if err := s.requireMultiplayerWrite(); err != nil {
		return nil, err
	}
	if err := agentToolkit.Decode(args, &emptyArgs{}); err != nil {
		return nil, err
	}
	result := s.Deps.Multiplayer.Disconnect()
	if err := multiplayerActionError("断开联机", result); err != nil {
		return nil, err
	}
	state, err := s.waitMultiplayerState(ctx, 3*time.Second, func(current multiplayer.State) (bool, error) {
		return current.Connection.State == mpConstant.ConnOffline, nil
	})
	if err != nil {
		return map[string]any{"disconnected": true, "message": "已请求断开联机，控制链路正在关闭"}, nil
	}
	return map[string]any{"disconnected": true, "connection": connectionSummary(state)}, nil
}

// toolCreateRoom 创建房间并等待房间快照就绪。
// 使用：create_room；边界：要求已在线且不在房间中；密码不进入返回值。
func (s *AgentService) toolCreateRoom(ctx context.Context, args json.RawMessage) (any, error) {
	if err := s.requireMultiplayerWrite(); err != nil {
		return nil, err
	}
	var input createRoomArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	state := s.Deps.Multiplayer.GetState()
	if state.Connection.State != mpConstant.ConnOnline {
		return nil, errors.New("联机控制链路未连接，请先调用 connect_multiplayer（需先在界面登录）")
	}
	if state.Room != nil {
		return nil, errors.New("当前已在房间中，请先调用 leave_room 或 close_room")
	}
	visibility := strings.ToLower(strings.TrimSpace(input.Visibility))
	if visibility == "" {
		visibility = "public"
	}
	if visibility != "public" && visibility != "private" {
		return nil, errors.New("visibility 只能为 public 或 private")
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		nickname := strings.TrimSpace(state.Account.Nickname)
		if nickname == "" {
			nickname = "我"
		}
		name = sanitizeRoomName(nickname + "的房间")
	}
	if length := len([]rune(name)); length < 1 || length > 32 {
		return nil, errors.New("房间名长度必须为 1 到 32 个字符")
	}
	password := input.Password
	if password != "" {
		if length := len([]rune(password)); length < 4 || length > 32 {
			return nil, errors.New("房间密码长度必须为 4 到 32 个字符")
		}
	}
	maxMembers := input.MaxMembers
	if maxMembers == 0 {
		maxMembers = 8
	}
	limit := 16
	if state.Session != nil && state.Session.Limits.MaxMembers > 0 {
		limit = state.Session.Limits.MaxMembers
	}
	if maxMembers < 2 || maxMembers > limit {
		return nil, fmt.Errorf("maxMembers 必须在 2 到 %d 之间", limit)
	}
	ports := make([]mpAPI.PortDecl, 0, max(len(input.Ports), 1))
	if len(input.Ports) == 0 {
		ports = append(ports, mpAPI.PortDecl{Proto: "tcp", Port: 8469, Count: 1, Label: "游戏"})
	} else {
		if len(input.Ports) > 8 {
			return nil, errors.New("端口声明最多 8 条")
		}
		for _, port := range input.Ports {
			proto := strings.ToLower(strings.TrimSpace(port.Proto))
			if proto != "tcp" && proto != "udp" && proto != "both" {
				return nil, errors.New("端口协议只能为 tcp、udp 或 both")
			}
			if port.Port < 1 || port.Port > 65535 {
				return nil, errors.New("端口号必须在 1 到 65535 之间")
			}
			count := port.Count
			if count == 0 {
				count = 1
			}
			if count < 1 || count > 32 {
				return nil, errors.New("端口数量必须在 1 到 32 之间")
			}
			labelRunes := []rune(strings.TrimSpace(port.Label))
			if len(labelRunes) > 16 {
				labelRunes = labelRunes[:16]
			}
			ports = append(ports, mpAPI.PortDecl{Proto: proto, Port: port.Port, Count: count, Label: string(labelRunes)})
		}
	}
	beforeNotice := noticeKey(state)
	result := s.Deps.Multiplayer.CreateRoom(mpAPI.RoomCreateRequest{
		Name: name, Visibility: visibility, Password: password, MaxMembers: maxMembers, Ports: ports,
	})
	if err := multiplayerActionError("创建房间", result); err != nil {
		return nil, err
	}
	state, err := s.waitMultiplayerState(ctx, 20*time.Second, func(current multiplayer.State) (bool, error) {
		if current.Room != nil && strings.TrimSpace(current.Room.Snapshot.RoomID) != "" {
			return true, nil
		}
		if noticeChanged(current, beforeNotice) {
			return false, noticeError(current)
		}
		return false, nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"created": true, "room": roomStateSummary(state)}, nil
}

// toolJoinRoom 加入房间并等待本地房间投影就绪。
// 使用：join_room；边界：roomId 与 inviteCode 必须且只能提供一个；密码不进入返回值。
func (s *AgentService) toolJoinRoom(ctx context.Context, args json.RawMessage) (any, error) {
	if err := s.requireMultiplayerWrite(); err != nil {
		return nil, err
	}
	var input joinRoomArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	roomID, inviteCode := strings.TrimSpace(input.RoomID), strings.TrimSpace(input.InviteCode)
	if (roomID == "") == (inviteCode == "") {
		return nil, errors.New("roomId 与 inviteCode 必须且只能提供一个")
	}
	state := s.Deps.Multiplayer.GetState()
	if state.Connection.State != mpConstant.ConnOnline {
		return nil, errors.New("联机控制链路未连接，请先调用 connect_multiplayer（需先在界面登录）")
	}
	if state.Room != nil {
		return nil, errors.New("当前已在房间中，请先调用 leave_room 或 close_room")
	}
	beforeNotice := noticeKey(state)
	result := s.Deps.Multiplayer.JoinRoom(mpAPI.RoomJoinRequest{RoomID: roomID, InviteCode: inviteCode, Password: input.Password})
	if err := multiplayerActionError("加入房间", result); err != nil {
		return nil, err
	}
	state, err := s.waitMultiplayerState(ctx, 25*time.Second, func(current multiplayer.State) (bool, error) {
		if current.Room != nil && strings.TrimSpace(current.Room.Snapshot.RoomID) != "" {
			return true, nil
		}
		if noticeChanged(current, beforeNotice) {
			return false, noticeError(current)
		}
		return false, nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"joined": true, "room": roomStateSummary(state),
		"localPorts": localPortSummaries(state.LocalPorts), "links": linkSummaries(state.Links),
	}, nil
}

// toolInviteRoom 为当前房间生成邀请码。
// 使用：invite_room；边界：仅房主可调用；返回邀请码、链接与过期时间。
func (s *AgentService) toolInviteRoom(ctx context.Context, args json.RawMessage) (any, error) {
	if err := s.requireMultiplayerWrite(); err != nil {
		return nil, err
	}
	if err := agentToolkit.Decode(args, &emptyArgs{}); err != nil {
		return nil, err
	}
	state := s.Deps.Multiplayer.GetState()
	if state.Room == nil {
		return nil, errors.New("当前不在房间中")
	}
	if state.Room.Role != mpConstant.RoleHost {
		return nil, errors.New("只有房主可以生成邀请码")
	}
	previousCode := ""
	if state.Room.Invite != nil {
		previousCode = state.Room.Invite.Code
	}
	result := s.Deps.Multiplayer.InviteRoom()
	if err := multiplayerActionError("生成邀请码", result); err != nil {
		return nil, err
	}
	state, err := s.waitMultiplayerState(ctx, 8*time.Second, func(current multiplayer.State) (bool, error) {
		if current.Room == nil || current.Room.Invite == nil {
			return false, nil
		}
		if previousCode == "" {
			return true, nil
		}
		return current.Room.Invite.Code != "" && current.Room.Invite.Code != previousCode, nil
	})
	if err != nil {
		// 服务端可能复用了同一邀请码或请求已成功但事件未产生；优先返回现有邀请码。
		current := s.Deps.Multiplayer.GetState()
		if current.Room != nil && current.Room.Invite != nil && current.Room.Invite.Code != "" {
			state = current
		} else {
			return nil, err
		}
	}
	if state.Room == nil || state.Room.Invite == nil {
		return nil, errors.New("未获取到邀请码，请稍后重试")
	}
	return map[string]any{
		"roomId": state.Room.Snapshot.RoomID,
		"invite": map[string]any{
			"code": state.Room.Invite.Code, "link": state.Room.Invite.Link, "expiresAtMs": state.Room.Invite.ExpiresAtMs,
		},
	}, nil
}

// toolLeaveRoom 以成员身份退出房间。
// 使用：leave_room；边界：房主需使用 close_room；等待房间投影清空。
func (s *AgentService) toolLeaveRoom(ctx context.Context, args json.RawMessage) (any, error) {
	if err := s.requireMultiplayerWrite(); err != nil {
		return nil, err
	}
	if err := agentToolkit.Decode(args, &emptyArgs{}); err != nil {
		return nil, err
	}
	state := s.Deps.Multiplayer.GetState()
	if state.Room == nil {
		return nil, errors.New("当前不在房间中")
	}
	if state.Room.Role == mpConstant.RoleHost {
		return nil, errors.New("当前是房主，请使用 close_room 关闭房间")
	}
	roomID := state.Room.Snapshot.RoomID
	result := s.Deps.Multiplayer.LeaveRoom()
	if err := multiplayerActionError("退出房间", result); err != nil {
		return nil, err
	}
	_, err := s.waitMultiplayerState(ctx, 10*time.Second, func(current multiplayer.State) (bool, error) {
		return current.Room == nil, nil
	})
	if err != nil {
		return nil, errors.New("已发送退出房间请求，但等待房间状态更新超时，请调用 get_multiplayer_state 确认")
	}
	return map[string]any{"left": true, "roomId": roomID}, nil
}

// toolCloseRoom 关闭当前房间。
// 使用：close_room；边界：仅房主可调用；等待房间投影清空。
func (s *AgentService) toolCloseRoom(ctx context.Context, args json.RawMessage) (any, error) {
	if err := s.requireMultiplayerWrite(); err != nil {
		return nil, err
	}
	if err := agentToolkit.Decode(args, &emptyArgs{}); err != nil {
		return nil, err
	}
	state := s.Deps.Multiplayer.GetState()
	if state.Room == nil {
		return nil, errors.New("当前不在房间中")
	}
	if state.Room.Role != mpConstant.RoleHost {
		return nil, errors.New("只有房主可以关闭房间")
	}
	roomID := state.Room.Snapshot.RoomID
	result := s.Deps.Multiplayer.CloseRoom()
	if err := multiplayerActionError("关闭房间", result); err != nil {
		return nil, err
	}
	_, err := s.waitMultiplayerState(ctx, 10*time.Second, func(current multiplayer.State) (bool, error) {
		return current.Room == nil, nil
	})
	if err != nil {
		return nil, errors.New("已发送关闭房间请求，但等待房间状态更新超时，请调用 get_multiplayer_state 确认")
	}
	return map[string]any{"closed": true, "roomId": roomID}, nil
}

// toolKickMember 踢出指定成员。
// 使用：kick_member；边界：必须明确 userId；仅房主可调用，不能踢出自己。
func (s *AgentService) toolKickMember(ctx context.Context, args json.RawMessage) (any, error) {
	if err := s.requireMultiplayerWrite(); err != nil {
		return nil, err
	}
	var input kickMemberArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	if input.UserID <= 0 {
		return nil, errors.New("userId 必须明确指定为正整数，请先调用 get_multiplayer_state 查看成员列表")
	}
	state := s.Deps.Multiplayer.GetState()
	if state.Room == nil {
		return nil, errors.New("当前不在房间中")
	}
	if state.Room.Role != mpConstant.RoleHost {
		return nil, errors.New("只有房主可以踢出成员")
	}
	if state.Account.UserID != 0 && state.Account.UserID == input.UserID {
		return nil, errors.New("不能踢出自己")
	}
	roomID := state.Room.Snapshot.RoomID
	result := s.Deps.Multiplayer.KickMember(input.UserID)
	if err := multiplayerActionError("踢出成员", result); err != nil {
		return nil, err
	}
	state, err := s.waitMultiplayerState(ctx, 10*time.Second, func(current multiplayer.State) (bool, error) {
		if current.Room == nil {
			return true, nil
		}
		for _, member := range current.Room.Snapshot.Members {
			if member.UserID == input.UserID {
				return false, nil
			}
		}
		return true, nil
	})
	if err != nil {
		return nil, errors.New("已发送踢出成员请求，但等待成员列表更新超时，请调用 get_multiplayer_state 确认")
	}
	return map[string]any{"kicked": true, "userId": input.UserID, "roomId": roomID, "room": roomStateSummary(state)}, nil
}

// toolRetryLink 手动重试成员数据链路。
// 使用：retry_link；边界：仅成员链路可用，房主调用返回现有服务错误。
func (s *AgentService) toolRetryLink(ctx context.Context, args json.RawMessage) (any, error) {
	if err := s.requireMultiplayerWrite(); err != nil {
		return nil, err
	}
	if err := agentToolkit.Decode(args, &emptyArgs{}); err != nil {
		return nil, err
	}
	state := s.Deps.Multiplayer.GetState()
	if state.Room == nil {
		return nil, errors.New("当前不在房间中")
	}
	if state.Room.Role != mpConstant.RoleMember {
		return nil, errors.New("只有加入房间的成员可以重试数据链路")
	}
	result := s.Deps.Multiplayer.RetryLink()
	if err := multiplayerActionError("重试数据链路", result); err != nil {
		return nil, err
	}
	current := s.Deps.Multiplayer.GetState()
	payload := map[string]any{
		"retried": true,
		"message": "已触发数据链路重试，可稍后调用 get_multiplayer_state 查看链路状态",
		"links":   linkSummaries(current.Links),
	}
	if current.Room != nil {
		payload["roomId"] = current.Room.Snapshot.RoomID
	}
	return payload, nil
}

// waitMultiplayerState 轮询联机投影直到条件满足、出现错误、取消或超时。
// 使用：联机异步意图等待；边界：每 200ms 读取一次 GetState，超时返回中文错误。
func (s *AgentService) waitMultiplayerState(ctx context.Context, timeout time.Duration, check func(multiplayer.State) (bool, error)) (multiplayer.State, error) {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	current := s.Deps.Multiplayer.GetState()
	for {
		if done, err := check(current); err != nil {
			return current, err
		} else if done {
			return current, nil
		}
		select {
		case <-ctx.Done():
			return current, errors.New("操作已取消")
		case <-deadline.C:
			return current, errors.New("等待联机状态变化超时，请稍后调用 get_multiplayer_state 查看")
		case <-ticker.C:
			current = s.Deps.Multiplayer.GetState()
		}
	}
}

// multiplayerActionError 将联机 ActionResult 转换为中文错误。
// 使用：每个联机意图调用后检查；边界：成功返回 nil，未登录/未连接给出明确操作指引。
func multiplayerActionError(action string, result multiplayer.ActionResult) error {
	if result.Code == mpConstant.CodeOK {
		return nil
	}
	switch result.Code {
	case 7:
		return errors.New("请先在界面登录账号，再使用联机功能")
	case mpConstant.CodeNotConnected:
		return errors.New("联机控制链路未连接，请先调用 connect_multiplayer 并等待连接成功（需先在界面登录）")
	case mpConstant.CodeAdmissionPaused:
		if message := strings.TrimSpace(result.Msg); message != "" {
			return fmt.Errorf("服务器已暂停创建或加入房间：%s", message)
		}
		return errors.New("服务器已暂停创建或加入房间")
	}
	message := strings.TrimSpace(result.Msg)
	if message == "" {
		message = fmt.Sprintf("%s失败（错误码 %d）", action, result.Code)
	}
	return errors.New(message)
}

// connectionStateError 将离线状态错误转换为中文错误。
// 使用：connect_multiplayer 等待期间发现连接失败；边界：使用已有错误文本或按错误码给出指引。
func connectionStateError(state multiplayer.State) error {
	if message := strings.TrimSpace(state.Connection.LastErrorMessage); message != "" {
		return errors.New(message)
	}
	code := state.Connection.LastErrorCode
	switch code {
	case 7, mpConstant.ReasonTokenInvalid:
		return errors.New("登录已失效，请先在界面重新登录账号")
	case mpConstant.CodeProtocolVersion, mpConstant.CodeClientTooOld:
		return errors.New("客户端版本与联机服务器不兼容，请更新应用")
	}
	if code != 0 {
		return fmt.Errorf("联机连接失败（错误码 %d）", code)
	}
	return errors.New("联机连接未成功")
}

// connectionSummary 转换连接状态摘要。
// 使用：联机工具返回；边界：不含 token 与会话秘密。
func connectionSummary(state multiplayer.State) map[string]any {
	return map[string]any{
		"state":            state.Connection.State,
		"lastErrorCode":    state.Connection.LastErrorCode,
		"lastErrorMessage": state.Connection.LastErrorMessage,
	}
}

// noticeKey 生成通知比较键。
// 使用：判断请求期间是否产生新的管理通知；边界：空通知返回空字符串。
func noticeKey(state multiplayer.State) string {
	if state.Notice == nil {
		return ""
	}
	return fmt.Sprintf("%d|%s", state.Notice.Code, state.Notice.Message)
}

// noticeChanged 判断请求期间是否出现新的管理通知。
// 使用：create/join 等待期间检测拒绝原因；边界：与请求前通知相同视为未变化。
func noticeChanged(state multiplayer.State, before string) bool {
	key := noticeKey(state)
	return key != "" && key != before
}

// noticeError 将管理通知转换为中文错误。
// 使用：create/join 收到新通知；边界：消息为空时退回错误码。
func noticeError(state multiplayer.State) error {
	if state.Notice == nil {
		return errors.New("联机操作被服务器拒绝")
	}
	if message := strings.TrimSpace(state.Notice.Message); message != "" {
		return errors.New(message)
	}
	return fmt.Errorf("联机操作被服务器拒绝（错误码 %d）", state.Notice.Code)
}

// sanitizeRoomName 清理房间名称并限制 32 字符。
// 使用：create_room 自动生成默认房名；边界：去除首尾空白与非法控制字符。
func sanitizeRoomName(value string) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) > 32 {
		runes = runes[:32]
	}
	text := strings.TrimSpace(string(runes))
	if text == "" {
		return "我的房间"
	}
	return text
}

// roomSummaryMap 转换大厅/预览房间摘要。
// 使用：list_lobby_rooms、resolve_room 与房间列表；边界：不包含任何地址。
func roomSummaryMap(room mpAPI.RoomSummary) map[string]any {
	return map[string]any{
		"roomId":       room.RoomID,
		"name":         room.Name,
		"hostNickname": room.HostNickname,
		"memberCount":  room.MemberCount,
		"maxMembers":   room.MaxMembers,
		"hasPassword":  room.HasPassword,
		"ports":        portSummaries(room.Ports),
		"createdAtMs":  room.CreatedAtMs,
	}
}

// summarizeRoomList 转换房间摘要列表。
// 使用：大厅与状态投影摘要；边界：最多 limit 条，超出丢弃。
func summarizeRoomList(list []mpAPI.RoomSummary, limit int) []map[string]any {
	items := make([]map[string]any, 0, min(len(list), limit))
	for index, room := range list {
		if index >= limit {
			break
		}
		items = append(items, roomSummaryMap(room))
	}
	return items
}

// roomStateSummary 转换当前房间投影摘要。
// 使用：get_multiplayer_state 与房间操作返回；边界：不包含密码、成员地址；包含房主邀请码（用于分享）。
func roomStateSummary(state multiplayer.State) map[string]any {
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
		"roomId":      snapshot.RoomID,
		"name":        snapshot.Name,
		"visibility":  snapshot.Visibility,
		"hasPassword": snapshot.HasPassword,
		"maxMembers":  snapshot.MaxMembers,
		"role":        view.Role,
		"host": map[string]any{
			"userId": snapshot.Host.UserID, "nickname": snapshot.Host.Nickname,
		},
		"members":     members,
		"memberCount": len(snapshot.Members) + 1,
		"ports":       portSummaries(snapshot.Ports),
		"createdAtMs": snapshot.CreatedAtMs,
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

// portSummaries 转换端口声明列表。
// 使用：房间摘要；边界：保持协议、起点、数量与标签。
func portSummaries(ports []mpAPI.PortDecl) []map[string]any {
	items := make([]map[string]any, 0, len(ports))
	for _, port := range ports {
		items = append(items, map[string]any{"proto": port.Proto, "port": port.Port, "count": port.Count, "label": port.Label})
	}
	return items
}

// localPortSummaries 转换成员本地端口列表。
// 使用：进房结果与状态摘要；边界：只提供 127.0.0.1 本地转发地址。
func localPortSummaries(ports []forward.LocalPort) []map[string]any {
	items := make([]map[string]any, 0, len(ports))
	for _, port := range ports {
		items = append(items, map[string]any{"label": port.Label, "proto": port.Proto, "address": port.Address})
	}
	return items
}

// linkSummaries 转换数据链路摘要列表。
// 使用：联机工具返回；边界：最多 32 条，诊断文本截断到 200 字。
func linkSummaries(links []multiplayer.LinkView) []map[string]any {
	items := make([]map[string]any, 0, min(len(links), 32))
	for index, link := range links {
		if index >= 32 {
			break
		}
		items = append(items, map[string]any{
			"userId": link.UserID, "state": link.State, "path": link.Path, "ipFamily": link.IPFamily,
			"rttMs": link.RTTMs, "error": link.Error, "detail": agentToolkit.Shorten(link.Detail, 200),
		})
	}
	return items
}

// lobbyReplyFromData 从 ActionResult.Data 提取大厅回复。
// 使用：list_lobby_rooms；边界：兼容指针与值两种类型。
func lobbyReplyFromData(data any) *mpAPI.LobbyListReply {
	switch value := data.(type) {
	case *mpAPI.LobbyListReply:
		return value
	case mpAPI.LobbyListReply:
		copied := value
		return &copied
	default:
		return nil
	}
}

// roomResolveReplyFromData 从 ActionResult.Data 提取房间预览回复。
// 使用：resolve_room；边界：兼容指针与值两种类型。
func roomResolveReplyFromData(data any) *mpAPI.RoomResolveReply {
	switch value := data.(type) {
	case *mpAPI.RoomResolveReply:
		return value
	case mpAPI.RoomResolveReply:
		copied := value
		return &copied
	default:
		return nil
	}
}
