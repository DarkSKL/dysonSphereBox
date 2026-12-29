package agent

// 文件职责：提供账号 AI、额度与站内信礼包的 Wails 接口。
// 使用：模型选择器、额度面板和收件箱。
// 边界：接口只暴露公开字段，身份验证和凭据续期由账号请求层处理。

import (
	"context"
	"errors"
	"strconv"

	"DysonSphereBox/apiDefinition/agentai"
	"DysonSphereBox/helper/agent/accountai"
)

// AccountAIModelsDTO 职责：返回可选模型；使用：主控模型选择器；边界：保持公开模型契约。
type AccountAIModelsDTO agentai.Models

// AccountAIQuotaDTO 职责：返回额度快照；使用：额度面板；边界：仅当前账号。
type AccountAIQuotaDTO agentai.Quota

// AccountAILedgerPageDTO 职责：返回额度流水；使用：额度明细分页；边界：不包含服务端内部字段。
type AccountAILedgerPageDTO agentai.LedgerPage

// OpsGiftDTO 职责：返回站内信礼包状态；使用：详情与领取回执；边界：接收记录 ID 保持原始整数精度。
type OpsGiftDTO struct {
	// RecipientID 职责：标识接收记录；使用：关联站内信；边界：通过字符串保留整数精度。
	RecipientID string `json:"recipientId"`
	// CampaignTitle 职责：提供投放标题；使用：礼包卡片；边界：由服务端返回。
	CampaignTitle string `json:"campaignTitle"`
	// GiftMode 职责：区分手动领取与自动到账；使用：选择按钮；边界：由投放决定。
	GiftMode string `json:"giftMode"`
	// GiftStatus 职责：描述最新领取状态；使用：按钮和状态提示；边界：不根据客户端时钟推断。
	GiftStatus string `json:"giftStatus"`
	// GiftTokens 职责：记录赠送额度；使用：礼包说明；边界：实际到账由服务端保证。
	GiftTokens int64 `json:"giftTokens"`
	// GiftValidDays 职责：记录有效天数；使用：卡片说明；边界：零表示永久。
	GiftValidDays int `json:"giftValidDays"`
	// ClaimExpireAt 职责：提供领取截止时间；使用：卡片提醒；边界：没有截止时间为 null。
	ClaimExpireAt *string `json:"claimExpireAt"`
	// ClaimedAt 职责：提供到账时间；使用：已领取状态；边界：未领取时为 null。
	ClaimedAt *string `json:"claimedAt"`
	// GrantID 职责：关联已发额度包；使用：识别领取回执；边界：未到账时为零。
	GrantID uint64 `json:"grantId"`
	// AvailableTokens 职责：提供最新可用余额；使用：领取后更新余额；边界：是本次查询的瞬时快照。
	AvailableTokens int64 `json:"availableTokens"`
}

// GetAccountAIModels 职责：读取账号 AI 开放状态与模型；使用：模型选择器；边界：未登录不发送请求。
func (s *AgentService) GetAccountAIModels() (AccountAIModelsDTO, error) {
	result, err := accountai.Models(context.Background())
	return AccountAIModelsDTO(result), err
}

// GetAccountAIQuota 职责：读取账号剩余额度；使用：主控余额和明细；边界：未登录不发送请求。
func (s *AgentService) GetAccountAIQuota() (AccountAIQuotaDTO, error) {
	result, err := accountai.Quota(context.Background())
	return AccountAIQuotaDTO(result), err
}

// GetAccountAILedgers 职责：查询当前账号额度流水；使用：分页面板；边界：非正数采用默认值，每页最多 100 条。
func (s *AgentService) GetAccountAILedgers(page int, pageSize int) (AccountAILedgerPageDTO, error) {
	if pageSize <= 0 {
		pageSize = 20
	}
	result, err := accountai.Ledgers(context.Background(), max(1, page), min(pageSize, 100))
	return AccountAILedgerPageDTO(result), err
}

// GetOpsGiftDetail 职责：查询最新礼包状态；使用：展开站内信；边界：接收记录 ID 必须是十进制正整数。
func (s *AgentService) GetOpsGiftDetail(recipientID string) (OpsGiftDTO, error) {
	return s.opsGift(recipientID, false)
}

// ClaimOpsGift 职责：领取当前账号收到的礼包；使用：用户点击领取；边界：未登录拒绝请求，重复领取由服务端幂等处理。
func (s *AgentService) ClaimOpsGift(recipientID string) (OpsGiftDTO, error) {
	return s.opsGift(recipientID, true)
}

// opsGift 职责：校验接收记录 ID 并投影回执；使用：礼包详情与领取；边界：无效 ID 不发送网络请求。
func (s *AgentService) opsGift(recipientID string, claim bool) (OpsGiftDTO, error) {
	id, err := strconv.ParseUint(recipientID, 10, 64)
	if err != nil || id == 0 {
		return OpsGiftDTO{}, errors.New("无效的站内信礼包接收记录")
	}
	result, err := accountai.Gift(context.Background(), id, claim)
	if err != nil {
		return OpsGiftDTO{}, err
	}
	return OpsGiftDTO{
		RecipientID: strconv.FormatUint(result.RecipientID, 10), CampaignTitle: result.CampaignTitle,
		GiftMode: result.GiftMode, GiftStatus: result.GiftStatus, GiftTokens: result.GiftTokens,
		GiftValidDays: result.GiftValidDays, ClaimExpireAt: result.ClaimExpireAt, ClaimedAt: result.ClaimedAt,
		GrantID: result.GrantID, AvailableTokens: result.AvailableTokens,
	}, nil
}
