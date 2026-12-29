package agent

// 文件职责：提供个人 OpenAI API Key 管理的 Wails 绑定。
// 使用：账号 AI 密钥管理面板。
// 边界：创建明文仅随创建结果交付，操作日志只记录成功事件。

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"DysonSphereBox/apiDefinition/agentai"
	"DysonSphereBox/helper/agent/accountai"
	"DysonSphereBox/helper/system/account"
)

// AccountAIAPIKeyDTO 职责：提供脱敏密钥摘要；使用：列表与创建回执；边界：ID 保留十进制字符串精度。
type AccountAIAPIKeyDTO struct {
	// ID 职责：标识个人密钥；使用：列表键和吊销参数；边界：禁止使用 JavaScript 数值转换。
	ID string `json:"id"`
	// Name 职责：提供用户命名；使用：列表展示；边界：不影响认证。
	Name string `json:"name"`
	// KeyPrefix 职责：提供可见前缀；使用：识别密钥；边界：不可用于认证。
	KeyPrefix string `json:"keyPrefix"`
	// Status 职责：提供密钥状态；使用：管理操作和状态提示；边界：以服务端返回为准。
	Status string `json:"status"`
	// ExpiresAt 职责：返回过期时间；使用：有效期展示；边界：永久为 null。
	ExpiresAt *string `json:"expiresAt"`
	// LastUsedAt 职责：返回最近使用时间；使用：列表展示；边界：尚未使用为 null。
	LastUsedAt *string `json:"lastUsedAt"`
	// CreatedAt 职责：返回创建时间；使用：列表展示；边界：保留服务端格式。
	CreatedAt string `json:"createdAt"`
}

// AccountAIAPIKeysDTO 职责：提供当前账号密钥配置、API 地址和列表；使用：管理面板；边界：不包含任何密钥明文。
type AccountAIAPIKeysDTO struct {
	// APIKeysEnabled 职责：指示个人密钥是否开放；使用：控制创建入口；边界：服务端仍会复核。
	APIKeysEnabled bool `json:"apiKeysEnabled"`
	// MaxKeysPerUser 职责：提供每人密钥上限；使用：面板展示；边界：以服务端设置为准。
	MaxKeysPerUser int `json:"maxKeysPerUser"`
	// BaseURL 职责：提供 OpenAI 兼容 API 地址；使用：显示和复制；边界：与本次密钥列表同属一个服务器。
	BaseURL string `json:"baseUrl"`
	// List 职责：返回脱敏密钥列表；使用：管理面板；边界：没有密钥时返回空数组。
	List []AccountAIAPIKeyDTO `json:"list"`
}

// CreateAccountAIAPIKeyDTO 职责：交付创建回执；使用：仅用于创建结果展示；边界：明文不可从列表找回。
type CreateAccountAIAPIKeyDTO struct {
	// Key 职责：返回新密钥摘要；使用：创建回执；边界：不包含明文。
	Key AccountAIAPIKeyDTO `json:"key"`
	// SecretKey 职责：交付一次性明文；使用：用户确认和复制；边界：禁止持久化和记录日志。
	SecretKey string `json:"secretKey"`
}

// GetAccountAIAPIKeys 职责：查询个人密钥列表；使用：管理面板打开或刷新；边界：未登录不发送请求。
func (s *AgentService) GetAccountAIAPIKeys() (AccountAIAPIKeysDTO, error) {
	result, baseURL, err := accountai.FetchAPIKeys(context.Background())
	if err != nil {
		return AccountAIAPIKeysDTO{}, err
	}
	list := make([]AccountAIAPIKeyDTO, 0, len(result.List))
	for _, key := range result.List {
		list = append(list, s.accountAIKeyDTO(key))
	}
	return AccountAIAPIKeysDTO{
		APIKeysEnabled: result.APIKeysEnabled, MaxKeysPerUser: result.MaxKeysPerUser, BaseURL: baseURL, List: list,
	}, nil
}

// CreateAccountAIAPIKey 职责：校验表单并创建个人密钥；使用：用户确认创建；边界：无效参数不发送请求，回执明文仅返回一次。
func (s *AgentService) CreateAccountAIAPIKey(name string, validDays int) (CreateAccountAIAPIKeyDTO, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 64 {
		return CreateAccountAIAPIKeyDTO{}, errors.New("密钥名称须为 1 至 64 个字符")
	}
	if validDays < 0 || validDays > 3650 {
		return CreateAccountAIAPIKeyDTO{}, errors.New("密钥有效期须为 0 至 3650 天")
	}
	result, err := accountai.CreateAPIKey(context.Background(), agentai.CreateAccountAIAPIKeyRequest{Name: name, ValidDays: validDays})
	if err != nil {
		return CreateAccountAIAPIKeyDTO{}, err
	}
	account.RecordStateChange("aiKeyCreated", "创建个人 API Key")
	return CreateAccountAIAPIKeyDTO{Key: s.accountAIKeyDTO(result.Key), SecretKey: result.SecretKey}, nil
}

// RevokeAccountAIAPIKey 职责：校验并吊销个人密钥；使用：用户确认吊销；边界：只接受十进制正整数 ID。
func (s *AgentService) RevokeAccountAIAPIKey(keyID string) error {
	id, err := strconv.ParseUint(keyID, 10, 64)
	if err != nil || id == 0 {
		return errors.New("无效的个人 API Key ID")
	}
	if err := accountai.RevokeAPIKey(context.Background(), id); err != nil {
		return err
	}
	account.RecordStateChange("aiKeyRevoked", "吊销个人 API Key")
	return nil
}

// accountAIKeyDTO 职责：转换密钥摘要；使用：列表与创建回执；边界：ID 转换不经过浮点数。
func (s *AgentService) accountAIKeyDTO(key agentai.AccountAIAPIKey) AccountAIAPIKeyDTO {
	return AccountAIAPIKeyDTO{
		ID: strconv.FormatUint(key.ID, 10), Name: key.Name, KeyPrefix: key.KeyPrefix, Status: key.Status,
		ExpiresAt: key.ExpiresAt, LastUsedAt: key.LastUsedAt, CreatedAt: key.CreatedAt,
	}
}
