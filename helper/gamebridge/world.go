package gamebridge

// 文件职责：解码协议级进档状态。使用：opcode 3、7 和物理提交复核。边界：不依赖任何具体游戏能力或业务响应。

import (
	"encoding/json"
	"errors"
	"strconv"
)

// decodeWorldSession 职责：校验阶段和时钟；使用：按线序处理应答及推送；边界：主菜单允许空存档。
func decodeWorldSession(data map[string]any) (SessionState, error) {
	var result SessionState
	raw, err := json.Marshal(data)
	if err != nil {
		return result, err
	}
	if err = json.Unmarshal(raw, &result); err != nil {
		return result, err
	}
	if result.Phase == "" {
		return result, errors.New("游戏桥未返回会话阶段")
	}
	if result.SessionID == "" {
		return result, nil
	}
	if !cursorID.MatchString(result.SessionID) || (result.Phase != "running" && result.Phase != "paused") {
		return SessionState{}, errors.New("游戏进档标识无效")
	}
	if _, err = observationTick(data); err != nil {
		return SessionState{}, err
	}
	return result, nil
}

// observationTick 职责：验证协议字符串时钟；使用：核验进档和遥测时间；边界：拒绝缺失、格式错误或负数。
func observationTick(data map[string]any) (int64, error) {
	raw, ok := data["tick"].(string)
	if !ok {
		return 0, errors.New("游戏桥未返回有效时钟")
	}
	tick, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || tick < 0 {
		return 0, errors.New("游戏桥时钟无效")
	}
	return tick, nil
}

// samePlanet 职责：比较可空星球标识；使用：观测一致性校验；边界：太空位置可为空。
func samePlanet(a, b *int) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }
