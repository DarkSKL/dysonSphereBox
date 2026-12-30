package agent

// 文件职责：为游戏助手的持久化目标和内部委派提供可信归属。
// 使用：游戏目标加载、任务注册和权限核验；边界：本地身份独立，账号目标按服务地址与已验证主体隔离。

import (
	"encoding/json"
	"strings"

	"DysonSphereBox/helper/system/account"
)

// gameOwnerIdentity 职责：生成跨重启稳定的游戏助手归属键；使用：目标存储及任务实例；边界：未验证的登录身份拒绝读取已保存账号目标，不包含会话令牌。
func gameOwnerIdentity() (string, bool) {
	state := account.SessionState()
	if !state.Authenticated {
		return "local", true
	}
	if !state.Verified || strings.TrimSpace(state.ServerKey) == "" || strings.TrimSpace(state.SubjectID) == "" {
		return "", false
	}
	identity, _ := json.Marshal([]string{state.ServerKey, state.SubjectID})
	return "account:" + string(identity), true
}
