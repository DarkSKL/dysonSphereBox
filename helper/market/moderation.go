package market

// 文件职责：校验市场治理公共参数并绑定当前已验证会话。
// 使用：市场服务提交治理下架或隐藏请求。
// 边界：不接受前端传入的身份，操作权限和目标保护由服务端判定。

import (
	"context"
	"strings"

	api "DysonSphereBox/apiDefinition"
	"DysonSphereBox/helper/cocreator"
	"DysonSphereBox/helper/system/account"
)

// ValidateModeration 职责：校验目标并规范化治理理由；使用：发起市场治理前；边界：沿用共创字符数与编码规则，另拒绝空字符。
func ValidateModeration(id uint, reason string) (string, error) {
	if id == 0 {
		return "", Failure("invalid", "治理目标编号无效")
	}
	if strings.ContainsRune(reason, '\x00') {
		return "", Failure("invalid", "治理理由不能包含空字符")
	}
	return cocreator.GovernanceReason(reason)
}

// DoModeration 职责：将路径和载荷绑定到当前会话；使用：无会话键参数的市场治理接口；边界：切号时拒绝旧请求，不回落游客。
func DoModeration[T any](ctx context.Context, desc *api.ApiDesc, id uint, payload any) (*T, error) {
	session, err := account.ServerRequests().Capture(desc, "")
	if err != nil {
		return nil, requestFailure(err)
	}
	in := Input(session.Scope.ID, id)
	in.Session, in.Payload = &session, payload
	return Do[*T](ctx, desc, in)
}
