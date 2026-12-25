package market

// 文件职责：连接市场协议与账号请求适配器。
// 使用：读、写、上传共用固定会话、业务错误和审计策略。
// 边界：不接受外部地址，不记录令牌、正文或下载签名。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	api "DysonSphereBox/apiDefinition"
	contract "DysonSphereBox/apiDefinition/market"
	"DysonSphereBox/constant/logging"
	"DysonSphereBox/core/request"
	"DysonSphereBox/helper/community/moderation"
	"DysonSphereBox/helper/forum"
	"DysonSphereBox/helper/system"
	"DysonSphereBox/helper/system/account"
)

// Input 职责：统一组装会话和路径；使用：市场服务；边界：无编号的端点不替换路径。
func Input(key string, id uint) request.Input {
	in := request.Input{SessionKey: key}
	if id != 0 {
		in.PathParams = contract.Path{ID: id}
		in.Target = strconv.FormatUint(uint64(id), 10)
	}
	return in
}

// AuthorResourceInput 职责：校验作者会话键和资源编号；使用：下架、重新上架与删除前构造路径和缓存目标；边界：身份和作品归属仍由请求层与服务端复核。
func AuthorResourceInput(key string, id uint) (request.Input, error) {
	if strings.TrimSpace(key) == "" {
		return request.Input{}, Failure("unauthorized", "请先登录账号")
	}
	if id == 0 {
		return request.Input{}, Failure("invalid", "目标编号无效")
	}
	return Input(key, id), nil
}

// Pages 职责：构造分页参数；使用：三个分页接口；边界：调用端分别指定最大页长。
func Pages(page, size, limit int) url.Values {
	if size <= 0 {
		size = 20
	}
	return url.Values{"page": {strconv.Itoa(max(1, page))}, "pageSize": {strconv.Itoa(min(limit, size))}}
}

// Do 职责：以全局服务器执行市场请求；使用：读写和流式上传；边界：所有私有入口必须显式提供会话键。
func Do[T any](ctx context.Context, desc *api.ApiDesc, in request.Input) (T, error) {
	return execute[T](ctx, account.ServerRequests(), desc, in)
}

// execute 职责：执行已声明的请求；使用：生产和回环测试；边界：无权操作不自动切换到其他身份。
func execute[T any](ctx context.Context, adapter *request.Adapter, desc *api.ApiDesc, in request.Input) (result T, err error) {
	if desc.Auth == api.AuthVerified && in.SessionKey == "" {
		return result, Failure("unauthorized", "请先登录账号")
	}
	result, err = request.Do[T](ctx, adapter, desc, in)
	if err != nil {
		return result, requestFailure(err)
	}
	return result, nil
}

// Failure 职责：编码 Wails 拒绝值；使用：业务校验和交互提示；边界：只传本地可控文案。
func Failure(reason, message string) error {
	data, _ := json.Marshal(map[string]string{"reason": reason, "message": message})
	return errors.New(string(data))
}

// messages 职责：白名单翻译业务原因；使用：映射网络失败；边界：不透传未知服务端错误。
var messages = map[string]string{
	"invalid": "请检查提交的参数", "invalidFile": "文件格式或内容校验未通过", "forbiddenFileType": "出于安全考虑，禁止此文件类型",
	"unauthorized": "请先登录并完成账号验证", "forbidden": "当前账号无权执行该操作", "selfReviewForbidden": "不能评价自己的资源",
	"cannotModifySelf": "不能对自己发布的内容执行治理操作，请使用作者下架或删除功能",
	"protectedTarget":  "目标作者受保护，无法对其内容执行治理操作",
	"muted":            "账号已被禁言", "banned": "账号已被封禁", "notFound": "内容不存在或已下架", "requestConflict": "提交内容发生冲突，请刷新后重试",
	"fileTooLarge": "文件超过该类型的体积上限", "quotaExceeded": "托管配额不足，请查看我的发布", "rateLimited": "操作频繁，请稍后再试",
	"unavailable": "资源市场暂不可用，请稍后重试", "stale": "账号或服务器已切换，请刷新", "marketUnsupported": "当前服务器暂未开启资源市场服务",
	"duplicateVersion": "版本号与当前或历史版本冲突", "versionTooLow": "版本号不能低于当前线上版本", "fileRequired": "发布新版本需上传新版本文件或粘贴新编码", "categoryRequired": "发布模组请至少选择 1 个模组分类", "duplicateFile": "所选文件内容与当前版本完全相同，无需发布新版本", "changelogRequired": "发布新版本请填写更新日志（至少 2 个字）",
}

// requestFailure 职责：区分资源下架与市场未启用；使用：JSON 和流响应；边界：不暴露传输错误中的 URL。
func requestFailure(err error) error {
	detail := request.Details(err)
	if detail == nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return Failure("timeout", "市场请求超时，请重试")
		}
		if errors.Is(err, context.Canceled) {
			return Failure("canceled", "操作已取消")
		}
		if forum.IsInvalidOSSLocation(err) {
			return Failure("requestFailed", "资源跳转地址不安全")
		}
		var local struct{ Reason, Message string }
		if json.Unmarshal([]byte(err.Error()), &local) == nil && local.Reason != "" && local.Message != "" {
			return err
		}
		return Failure("requestFailed", "资源传输失败，请稍后重试")
	}
	if blocked := moderation.DecodeFailure(detail.Code, detail.Data); blocked != nil {
		return blocked
	}
	var body struct{ Reason string }
	if detail.Code == 7 {
		_ = json.Unmarshal(detail.Data, &body)
	}
	switch detail.Kind {
	case request.Unauthorized, request.AuthRequired:
		body.Reason = "unauthorized"
	case request.PasswordRequired:
		return Failure("passwordRequired", "请先修改账号密码")
	case request.Stale:
		body.Reason = "stale"
	}
	if detail.Status == http.StatusNotFound && body.Reason != "notFound" {
		body.Reason = "marketUnsupported"
	}
	if detail.Status == http.StatusTooManyRequests {
		if detail.RetryAfterSeconds > 0 {
			return Failure("rateLimited", fmt.Sprintf("操作频繁，请在 %d 秒后重试", detail.RetryAfterSeconds))
		}
		body.Reason = "rateLimited"
	}
	if msg, ok := messages[body.Reason]; ok {
		return Failure(body.Reason, msg)
	}
	return Failure("unavailable", messages["unavailable"])
}

// Record 职责：记录已确认的市场动作；使用：写入或本地导出成功后；边界：仅记录事件和编号。
func Record(event string, id uint) {
	system.RecordLogSilently(system.LogEntry{Namespace: "market." + event, Source: "backend.market", Level: logging.Info, Handler: logging.System,
		Action: "资源市场操作完成", Reason: "市场服务已确认操作", Data: map[string]interface{}{"event": event, "id": id}})
}
