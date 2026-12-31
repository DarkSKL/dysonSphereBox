package agentai

// 文件职责：声明桌面账号 AI 路由与请求策略。
// 使用：账号 AI 请求 helper 与推理传输引用相对路径。
// 边界：路径位于盒子服务器配置的前缀内，查询与领取均实时请求。

import (
	"net/http"

	api "DysonSphereBox/apiDefinition"
)

// 职责：保存客户端 AI 路由；使用：按账号操作选择；边界：不包含服务器地址和查询参数。
const (
	// APIURLModels 职责：查询模型目录；使用：模型选择；边界：仅返回公开模型。
	APIURLModels = "/client/ai/models"
	// APIURLQuota 职责：查询额度；使用：额度面板；边界：仅当前账号。
	APIURLQuota = "/client/ai/quota"
	// APIURLLedgers 职责：查询流水；使用：分页；边界：仅当前账号。
	APIURLLedgers = "/client/ai/ledgers"
	// APIURLGift 职责：查询礼包；使用：站内信详情；边界：必须代入当前接收记录 ID。
	APIURLGift = "/client/ai/gifts/{{RecipientID}}"
	// APIURLClaimGift 职责：领取礼包；使用：站内信操作；边界：重复提交由服务端幂等处理。
	APIURLClaimGift = APIURLGift + "/claim"
	// APIURLAccountAIKeys 职责：查询和创建个人 API Key；使用：密钥管理；边界：只操作当前账号。
	APIURLAccountAIKeys = "/client/ai/keys"
	// APIURLAccountAIKeyDelete 职责：定位待吊销的个人 API Key；使用：密钥管理；边界：必须代入有效密钥 ID。
	APIURLAccountAIKeyDelete = "/client/ai/keys/{{KeyID}}"
)

// 职责：声明 JSON 接口；使用：账号 AI helper；边界：需持有 token，响应不缓存。
var (
	// ModelsAPI 职责：描述模型查询；使用：模型选择；边界：不读写第三方配置。
	ModelsAPI = endpoint("agentAI.models", "查询账号模型", http.MethodGet, APIURLModels)
	// QuotaAPI 职责：描述额度查询；使用：额度面板；边界：只查询本人。
	QuotaAPI = endpoint("agentAI.quota", "查询账号额度", http.MethodGet, APIURLQuota)
	// LedgersAPI 职责：描述流水查询；使用：分页读取；边界：只查询本人。
	LedgersAPI = endpoint("agentAI.ledgers", "查询额度流水", http.MethodGet, APIURLLedgers)
	// GiftAPI 职责：描述礼包详情；使用：展开站内信；边界：只查询本人的投递。
	GiftAPI = endpoint("agentAI.gift", "查询站内信礼包", http.MethodGet, APIURLGift)
	// ClaimGiftAPI 职责：描述礼包领取；使用：用户点击领取；边界：执行一次 POST，服务端保证幂等。
	ClaimGiftAPI = endpoint("agentAI.claimGift", "领取站内信礼包", http.MethodPost, APIURLClaimGift)
	// AccountAIKeysAPI 职责：描述个人密钥查询；使用：打开密钥管理；边界：返回脱敏列表。
	AccountAIKeysAPI = endpoint("agentAI.keys", "查询个人 API Key", http.MethodGet, APIURLAccountAIKeys)
	// CreateAccountAIKeyAPI 职责：描述个人密钥创建；使用：用户确认创建；边界：一次性明文禁止缓存和记录。
	CreateAccountAIKeyAPI = endpoint("agentAI.createKey", "创建个人 API Key", http.MethodPost, APIURLAccountAIKeys)
	// RevokeAccountAIKeyAPI 职责：描述个人密钥吊销；使用：用户确认吊销；边界：只提交一次 DELETE。
	RevokeAccountAIKeyAPI = endpoint("agentAI.revokeKey", "吊销个人 API Key", http.MethodDelete, APIURLAccountAIKeyDelete)
)

// endpoint 职责：声明共享认证策略；使用：构建账号 AI JSON 契约；边界：业务失败提示只供 helper 匹配已知错误码。
func endpoint(id, title, method, path string) *api.ApiDesc {
	return &api.ApiDesc{
		ID: id, Description: title, Method: method, URL: path, Auth: api.AuthToken, Sensitive: true,
		Envelope: api.EnvelopePolicy{RequireMessage: true, RequireData: true, ObjectData: true, BusinessHint: path == APIURLGift || path == APIURLClaimGift},
	}
}

// GiftPath 职责：携带接收记录 ID；使用：解析礼包路由；边界：由调用方保证为正整数。
type GiftPath struct {
	// RecipientID 职责：指定站内信接收记录；使用：替换路径参数；边界：不使用消息 ID。
	RecipientID uint64
}
