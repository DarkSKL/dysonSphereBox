package accountai

// 文件职责：使用账号会话执行模型、额度、流水、礼包和密钥管理请求。
// 使用：AgentService 账号 AI 绑定。
// 边界：调用共享请求适配器处理认证，并仅发布固定中文错误。

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	api "DysonSphereBox/apiDefinition"
	"DysonSphereBox/apiDefinition/agentai"
	"DysonSphereBox/core/request"
	"DysonSphereBox/helper/system/account"
)

// Models 职责：读取公开模型；使用：模型选择和校验；边界：无模型返回空列表。
func Models(ctx context.Context) (agentai.Models, error) {
	result, err := fetch[agentai.Models](ctx, agentai.ModelsAPI, request.Input{})
	if result.Models == nil {
		result.Models = []agentai.PublicModel{}
	}
	return result, err
}

// Quota 职责：读取当前余额；使用：额度明细；边界：无额度包返回空列表。
func Quota(ctx context.Context) (agentai.Quota, error) {
	result, err := fetch[agentai.Quota](ctx, agentai.QuotaAPI, request.Input{})
	if result.Grants == nil {
		result.Grants = []agentai.Grant{}
	}
	return result, err
}

// Ledgers 职责：按页读取额度流水；使用：余额面板；边界：分页由服务端复核。
func Ledgers(ctx context.Context, page, pageSize int) (agentai.LedgerPage, error) {
	query := url.Values{"page": {strconv.Itoa(page)}, "pageSize": {strconv.Itoa(pageSize)}}
	result, err := fetch[agentai.LedgerPage](ctx, agentai.LedgersAPI, request.Input{Query: query})
	if result.List == nil {
		result.List = []agentai.Ledger{}
	}
	return result, err
}

// Gift 职责：查领指定礼包；使用：详情展开或明确领取；边界：不缓存、不重试写入，幂等入账由服务端保证。
func Gift(ctx context.Context, recipientID uint64, claim bool) (agentai.Gift, error) {
	endpoint := agentai.GiftAPI
	if claim {
		endpoint = agentai.ClaimGiftAPI
	}
	result, err := fetch[agentai.Gift](ctx, endpoint, request.Input{PathParams: agentai.GiftPath{RecipientID: recipientID}})
	if err == nil && result.RecipientID != recipientID {
		return agentai.Gift{}, errors.New("服务器返回的站内信礼包与请求不匹配")
	}
	return result, err
}

// fetch 职责：固定本次会话并发送 JSON 请求；使用：各接口共用；边界：无凭据不发送请求，保留调用方已捕获的会话。
func fetch[T any](ctx context.Context, endpoint *api.ApiDesc, input request.Input) (T, error) {
	var zero T
	if input.Session == nil {
		session, err := account.AccountAIDataSession(endpoint)
		if err != nil {
			return zero, failure(err, endpoint)
		}
		input.Session = &session
	}
	value, err := request.Do[T](ctx, account.ServerRequests(), endpoint, input)
	if err != nil {
		return zero, failure(err, endpoint)
	}
	return value, nil
}

// failure 职责：翻译接口错误；使用：返回 UI 提示；边界：不直传远端消息、正文或请求头。
func failure(err error, endpoint *api.ApiDesc) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("账号 AI 请求超时，请稍后重试")
	}
	var safe interface{ PlainMessage() string }
	if errors.As(err, &safe) {
		return errors.New(safe.PlainMessage())
	}
	if detail := request.Details(err); detail != nil {
		switch detail.Kind {
		case request.AuthRequired, request.Unavailable:
			return errors.New("请先登录 DysonSphereBox 账号")
		case request.Unauthorized:
			return errors.New("账号登录已失效，请重新登录")
		case request.PasswordRequired:
			return errors.New("请先修改账号密码")
		case request.Stale:
			return errors.New("账号会话或服务器已切换，请重试")
		case request.BusinessFailed:
			if detail.Message == "gift_expired" {
				return errors.New("礼包领取已过期")
			}
		}
		switch detail.Status {
		case http.StatusNotFound:
			switch endpoint {
			case agentai.GiftAPI, agentai.ClaimGiftAPI:
				return errors.New("未找到此站内信礼包")
			case agentai.RevokeAccountAIKeyAPI:
				return errors.New("未找到此个人 API Key")
			}
		case http.StatusTooManyRequests:
			return errors.New("操作过于频繁，请稍后重试")
		}
	}
	return errors.New("账号 AI 请求失败，请稍后重试")
}
