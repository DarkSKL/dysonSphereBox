package agentai

// 文件职责：描述账号 AI 客户端接口的公开响应。
// 使用：供请求 helper 解码并投影到 Wails。
// 边界：不接收模型上游地址、真实模型名或密钥。

// Models 职责：承载账号开放状态与模型目录；使用：主控模型选择；边界：关闭时可返回空列表。
type Models struct {
	// Enabled 职责：标识账号 AI 是否开放；使用：控制入口；边界：与登录态独立。
	Enabled bool `json:"enabled"`
	// DefaultModel 职责：记录默认公开编码；使用：解析 auto；边界：未设置时为空。
	DefaultModel string `json:"defaultModel"`
	// Models 职责：列出可用模型；使用：选项渲染；边界：排序由服务端决定。
	Models []PublicModel `json:"models"`
}

// PublicModel 职责：描述可选模型；使用：展示、校验编码和生成思考参数；边界：只包含客户端公开字段。
type PublicModel struct {
	// Code 职责：标识公开模型；使用：发送请求和保存选择；边界：不使用上游模型名。
	Code string `json:"code"`
	// Name 职责：提供模型名称；使用：选项标题；边界：不用于路由。
	Name string `json:"name"`
	// Description 职责：描述用途；使用：选项提示；边界：允许为空。
	Description string `json:"description"`
	// Badge 职责：提供模型标签；使用：选项展示；边界：允许为空。
	Badge string `json:"badge"`
	// IsDefault 职责：标识默认模型；使用：选项展示；边界：以服务端为准。
	IsDefault bool `json:"isDefault"`
	// SupportsThinking 职责：标识是否能选择档位；使用：控制参数和控件；边界：关闭时忽略档位表。
	SupportsThinking bool `json:"supportsThinking"`
	// ThinkingProtocol 职责：指定请求参数格式；使用：构造兼容请求；边界：只识别约定协议。
	ThinkingProtocol string `json:"thinkingProtocol"`
	// AllowedEfforts 职责：保存公开档位和映射；使用：校验选择；边界：具体映射由服务端执行。
	AllowedEfforts map[string]string `json:"allowedEfforts"`
	// InputMultiplier 职责：提供输入计费倍率；使用：模型列表；边界：实际扣减由服务端计算。
	InputMultiplier float64 `json:"inputMultiplier"`
	// OutputMultiplier 职责：提供输出计费倍率；使用：模型列表；边界：实际扣减由服务端计算。
	OutputMultiplier float64 `json:"outputMultiplier"`
	// MaxOutputTokens 职责：提供输出上限；使用：模型信息；边界：服务端可按余额降低。
	MaxOutputTokens int `json:"maxOutputTokens"`
}

// Quota 职责：描述账号额度快照；使用：余额与额度包面板；边界：仅当前账号。
type Quota struct {
	// Enabled 职责：记录功能开放状态；使用：额度展示；边界：关闭时仍可查询。
	Enabled bool `json:"enabled"`
	// AvailableTokens 职责：记录可用余额；使用：余额提示；边界：不包含已冻结额度。
	AvailableTokens int64 `json:"availableTokens"`
	// ReservedTokens 职责：记录冻结额度；使用：额度明细；边界：结算后会变化。
	ReservedTokens int64 `json:"reservedTokens"`
	// ExpiringSoonTokens 职责：记录近期过期额度；使用：过期提示；边界：时间窗由服务端决定。
	ExpiringSoonTokens int64 `json:"expiringSoonTokens"`
	// NextExpireAt 职责：记录最近过期时间；使用：额度提示；边界：无过期时间为 null。
	NextExpireAt *string `json:"nextExpireAt"`
	// RateLimit 职责：保存频控快照；使用：额度面板；边界：以后端即时判定为准。
	RateLimit RateLimit `json:"rateLimit"`
	// Grants 职责：列出额度包；使用：额度明细；边界：只包括服务端授权返回的额度包。
	Grants []Grant `json:"grants"`
}

// RateLimit 职责：描述请求频控；使用：额度明细；边界：各字段由服务端统计。
type RateLimit struct {
	// RPM 职责：每分钟请求上限；使用：频控提示；边界：按当前账号身份计算。
	RPM int `json:"rpm"`
	// RPD 职责：每日请求上限；使用：频控提示；边界：每日窗口由服务端维护。
	RPD int `json:"rpd"`
	// UsedToday 职责：今日已用次数；使用：频控提示；边界：为查询时快照。
	UsedToday int64 `json:"usedToday"`
	// MaxConcurrency 职责：记录账号实际生效的并发上限；使用：额度面板；边界：以服务端即时判定为准。
	MaxConcurrency int `json:"maxConcurrency"`
}

// Grant 职责：描述额度包摘要；使用：额度明细列表；边界：不包含内部入账键。
type Grant struct {
	// ID 职责：标识额度包；使用：列表键；边界：由服务端生成。
	ID uint64 `json:"id"`
	// SourceType 职责：描述额度来源；使用：分类展示；边界：允许服务端扩展枚举。
	SourceType string `json:"sourceType"`
	// Title 职责：提供额度包名称；使用：列表展示；边界：由服务端返回。
	Title string `json:"title"`
	// TotalTokens 职责：记录初始额度；使用：额度明细；边界：不随消费改变。
	TotalTokens int64 `json:"totalTokens"`
	// RemainingTokens 职责：记录剩余额度；使用：额度明细；边界：可包含已冻结部分。
	RemainingTokens int64 `json:"remainingTokens"`
	// ExpiresAt 职责：记录过期时间；使用：额度明细；边界：永久为 null。
	ExpiresAt *string `json:"expiresAt"`
	// Status 职责：记录额度包状态；使用：状态提示；边界：由服务端维护。
	Status string `json:"status"`
}

// LedgerPage 职责：返回当前账号流水分页；使用：额度面板；边界：页码和页大小取服务端的实际值。
type LedgerPage struct {
	// Page 职责：返回页码；使用：分页定位；边界：从 1 起。
	Page int `json:"page"`
	// PageSize 职责：返回实际页容量；使用：分页计算；边界：服务端至多返回 100 条。
	PageSize int `json:"pageSize"`
	// Total 职责：返回流水总数；使用：分页器；边界：可能随新流水变化。
	Total int64 `json:"total"`
	// List 职责：返回当前页；使用：明细展示；边界：排序由服务端决定。
	List []Ledger `json:"list"`
}

// Ledger 职责：描述用户可见流水；使用：额度变动说明；边界：不暴露其他主体或操作人员。
type Ledger struct {
	// ID 职责：标识流水；使用：列表键；边界：由服务端生成。
	ID uint64 `json:"id"`
	// GrantID 职责：关联额度包；使用：识别变动来源；边界：无关联时为零。
	GrantID uint64 `json:"grantId"`
	// ChangeType 职责：分类额度变动；使用：流水展示；边界：由服务端定义。
	ChangeType string `json:"changeType"`
	// DeltaTokens 职责：记录变动额度；使用：显示增减；边界：扣减为负数。
	DeltaTokens int64 `json:"deltaTokens"`
	// BalanceAfter 职责：记录变动后余额；使用：流水展示；边界：是历史快照。
	BalanceAfter int64 `json:"balanceAfter"`
	// RefType 职责：分类关联业务；使用：流水来源展示；边界：允许为空。
	RefType string `json:"refType"`
	// RefID 职责：标识关联业务；使用：流水来源展示；边界：允许为空。
	RefID string `json:"refId"`
	// ModelCode 职责：关联公开模型；使用：消费详情；边界：非推理流水可以为空。
	ModelCode string `json:"modelCode"`
	// PromptTokens 职责：记录输入用量；使用：消费详情；边界：非推理流水为零。
	PromptTokens int64 `json:"promptTokens"`
	// CompletionTokens 职责：记录输出用量；使用：消费详情；边界：非推理流水为零。
	CompletionTokens int64 `json:"completionTokens"`
	// Remark 职责：提供展示说明；使用：流水详情；边界：可为空。
	Remark string `json:"remark"`
	// CreatedAt 职责：记录流水时间；使用：展示 RFC3339 时间；边界：保留服务端格式。
	CreatedAt string `json:"createdAt"`
}

// Gift 职责：承载查询或领取后的礼包状态；使用：站内信详情；边界：数字接收记录 ID 在 IPC 出口转换为字符串。
type Gift struct {
	// RecipientID 职责：标识接收记录；使用：核对礼包与通知归属；边界：完整解码服务端整数。
	RecipientID uint64 `json:"recipientId"`
	// CampaignTitle 职责：提供礼包标题；使用：卡片展示；边界：由服务端返回。
	CampaignTitle string `json:"campaignTitle"`
	// GiftMode 职责：区分手动领取和自动到账；使用：卡片动作；边界：由投放时决定。
	GiftMode string `json:"giftMode"`
	// GiftStatus 职责：描述礼包最新状态；使用：领取按钮；边界：以服务端为准。
	GiftStatus string `json:"giftStatus"`
	// GiftTokens 职责：记录赠送额度；使用：礼包说明；边界：领取结果由状态与额度包决定。
	GiftTokens int64 `json:"giftTokens"`
	// GiftValidDays 职责：表示额度包有效天数；使用：礼包说明；边界：零代表永久。
	GiftValidDays int `json:"giftValidDays"`
	// ClaimExpireAt 职责：记录领取截止时间；使用：卡片提醒；边界：无截止时间为 null。
	ClaimExpireAt *string `json:"claimExpireAt"`
	// ClaimedAt 职责：记录到账时间；使用：已领取展示；边界：未领取为 null。
	ClaimedAt *string `json:"claimedAt"`
	// GrantID 职责：关联到账额度包；使用：识别幂等回执；边界：未到账时为零。
	GrantID uint64 `json:"grantId"`
	// AvailableTokens 职责：返回当前余额；使用：领取结果；边界：可在后续推理后变化。
	AvailableTokens int64 `json:"availableTokens"`
}
