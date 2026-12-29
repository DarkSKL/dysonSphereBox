package agentai

// 文件职责：声明个人 API Key 管理的远端数据契约。
// 使用：账号 AI 请求层编解码查询、创建和吊销请求。
// 边界：明文密钥仅出现在创建响应中。

// AccountAIAPIKey 职责：承载个人密钥摘要；使用：列表与创建回执；边界：不包含完整密钥。
type AccountAIAPIKey struct {
	// ID 职责：标识密钥；使用：列表和吊销；边界：在 Wails 出口转换为字符串。
	ID uint64 `json:"id"`
	// Name 职责：保存用户命名；使用：列表展示；边界：不参与认证。
	Name string `json:"name"`
	// KeyPrefix 职责：提供脱敏前缀；使用：帮助用户识别密钥；边界：不可用于认证。
	KeyPrefix string `json:"keyPrefix"`
	// Status 职责：提供密钥状态；使用：列表和操作按钮；边界：以服务端为准。
	Status string `json:"status"`
	// ExpiresAt 职责：提供过期时间；使用：有效期展示；边界：永久密钥为 null。
	ExpiresAt *string `json:"expiresAt"`
	// LastUsedAt 职责：提供最近使用时间；使用：列表展示；边界：尚未使用为 null。
	LastUsedAt *string `json:"lastUsedAt"`
	// CreatedAt 职责：提供创建时间；使用：列表展示；边界：保留服务端时间格式。
	CreatedAt string `json:"createdAt"`
}

// AccountAIAPIKeysData 职责：承载个人密钥列表和功能设置；使用：打开密钥管理；边界：仅包含当前账号的摘要。
type AccountAIAPIKeysData struct {
	// APIKeysEnabled 职责：指示个人密钥是否开放；使用：控制创建入口；边界：以服务端设置为准。
	APIKeysEnabled bool `json:"apiKeysEnabled"`
	// MaxKeysPerUser 职责：提供每人密钥上限；使用：显示创建限制；边界：服务端执行上限。
	MaxKeysPerUser int `json:"maxKeysPerUser"`
	// List 职责：列出当前账号密钥；使用：管理面板；边界：只返回摘要。
	List []AccountAIAPIKey `json:"list"`
}

// CreateAccountAIAPIKeyRequest 职责：描述密钥创建参数；使用：提交创建请求；边界：服务端复核名称和有效期。
type CreateAccountAIAPIKeyRequest struct {
	// Name 职责：指定密钥名称；使用：创建表单；边界：长度为 1 至 64 个 Unicode 码点。
	Name string `json:"name"`
	// ValidDays 职责：指定有效天数；使用：创建表单；边界：0 表示永久，最大值为 3650。
	ValidDays int `json:"validDays"`
}

// CreateAccountAIAPIKeyData 职责：承载创建回执；使用：创建后显示一次；边界：禁止缓存和记录明文密钥。
type CreateAccountAIAPIKeyData struct {
	// Key 职责：提供新密钥摘要；使用：创建回执和列表刷新；边界：不包含明文。
	Key AccountAIAPIKey `json:"key"`
	// SecretKey 职责：交付一次性明文；使用：用户确认并复制；边界：不得写入日志或持久化。
	SecretKey string `json:"secretKey"`
}

// AccountAIAPIKeyPath 职责：携带待吊销密钥 ID；使用：解析吊销路由；边界：由服务层校验为正整数。
type AccountAIAPIKeyPath struct {
	// KeyID 职责：指定待吊销密钥；使用：替换路径参数；边界：不接受密钥明文或前缀。
	KeyID uint64
}
