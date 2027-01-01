package multiplayer

// 文件职责：等待异步联机结果并翻译服务错误。使用：连接和房间命令复用。边界：有限超时与上下文取消，不建立第二个连接。

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	mpConstant "DysonSphereBox/constant/multiplayer"
	svc "DysonSphereBox/service/multiplayer"
)

// waitMultiplayerState 职责：轮询联机投影直到条件满足、出现错误、取消或超时。
// 使用：联机异步意图等待；边界：每 200ms 读取一次 GetState，超时返回中文错误。
func (s Tools) waitMultiplayerState(ctx context.Context, timeout time.Duration, check func(svc.State) (bool, error)) (svc.State, error) {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	current := s.Multiplayer.GetState()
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
			current = s.Multiplayer.GetState()
		}
	}
}

// multiplayerActionError 职责：将联机 ActionResult 转换为中文错误。
// 使用：每个联机意图调用后检查；边界：成功返回 nil，未登录/未连接给出明确操作指引。
func multiplayerActionError(action string, result svc.ActionResult) error {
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

// connectionStateError 职责：将离线状态错误转换为中文错误。
// 使用：connect_multiplayer 等待期间发现连接失败；边界：使用已有错误文本或按错误码给出指引。
func connectionStateError(state svc.State) error {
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

// connectionSummary 职责：转换连接状态摘要。
// 使用：联机工具返回；边界：不含 token 与会话秘密。
func connectionSummary(state svc.State) map[string]any {
	return map[string]any{
		"state": state.Connection.State, "lastErrorCode": state.Connection.LastErrorCode,
		"lastErrorMessage": state.Connection.LastErrorMessage,
	}
}

// noticeKey 职责：生成通知比较键。
// 使用：判断请求期间是否产生新的管理通知；边界：空通知返回空字符串。
func noticeKey(state svc.State) string {
	if state.Notice == nil {
		return ""
	}
	return fmt.Sprintf("%d|%s", state.Notice.Code, state.Notice.Message)
}

// noticeChanged 职责：判断请求期间是否出现新的管理通知。
// 使用：create/join 等待期间检测拒绝原因；边界：与请求前通知相同视为未变化。
func noticeChanged(state svc.State, before string) bool {
	key := noticeKey(state)
	return key != "" && key != before
}

// noticeError 职责：将管理通知转换为中文错误。
// 使用：create/join 收到新通知；边界：消息为空时退回错误码。
func noticeError(state svc.State) error {
	if state.Notice == nil {
		return errors.New("联机操作被服务器拒绝")
	}
	if message := strings.TrimSpace(state.Notice.Message); message != "" {
		return errors.New(message)
	}
	return fmt.Errorf("联机操作被服务器拒绝（错误码 %d）", state.Notice.Code)
}
