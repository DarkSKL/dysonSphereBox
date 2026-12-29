package accountai

// 文件职责：封装当前账号的个人 API Key 管理请求。
// 使用：AgentService 密钥管理绑定。
// 边界：复用当前账号会话的 ServerClient 与 x-token，不缓存或记录响应正文。

import (
	"context"
	"errors"

	"DysonSphereBox/apiDefinition/agentai"
	"DysonSphereBox/core/request"
	"DysonSphereBox/helper/system/account"
)

// FetchAPIKeys 职责：查询脱敏密钥列表及配套 API 地址；使用：打开管理面板；边界：切服或切号时丢弃旧会话结果。
func FetchAPIKeys(ctx context.Context) (agentai.AccountAIAPIKeysData, string, error) {
	endpoint := agentai.AccountAIKeysAPI
	session, err := account.AccountAIDataSession(endpoint)
	if err != nil {
		return agentai.AccountAIAPIKeysData{}, "", failure(err, endpoint)
	}
	baseURL := OpenAIBaseURL()
	result, err := fetch[agentai.AccountAIAPIKeysData](ctx, endpoint, request.Input{Session: &session})
	if err != nil {
		return agentai.AccountAIAPIKeysData{}, "", err
	}
	return result, baseURL, nil
}

// CreateAPIKey 职责：向当前账号申请个人密钥；使用：创建操作；边界：只在本次响应中返回明文。
func CreateAPIKey(ctx context.Context, payload agentai.CreateAccountAIAPIKeyRequest) (agentai.CreateAccountAIAPIKeyData, error) {
	result, err := fetch[agentai.CreateAccountAIAPIKeyData](ctx, agentai.CreateAccountAIKeyAPI, request.Input{Payload: payload})
	if err == nil && (result.Key.ID == 0 || result.SecretKey == "") {
		return agentai.CreateAccountAIAPIKeyData{}, errors.New("服务器未返回完整的个人 API Key 创建结果")
	}
	return result, err
}

// RevokeAPIKey 职责：吊销当前账号指定密钥；使用：接收已校验的 ID；边界：所有权由服务端复核。
func RevokeAPIKey(ctx context.Context, keyID uint64) error {
	_, err := fetch[struct{}](ctx, agentai.RevokeAccountAIKeyAPI, request.Input{PathParams: agentai.AccountAIAPIKeyPath{KeyID: keyID}})
	return err
}

// OpenAIBaseURL 职责：拼接当前盒子服务器的 OpenAI 兼容地址；使用：显示和复制；边界：服务器地址无效时返回空字符串。
func OpenAIBaseURL() string {
	return account.AccountAIBaseURL()
}
