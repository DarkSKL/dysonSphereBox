package account

// 文件职责：实现账号认证与资料相关的后端流程。
// 使用：service/system/AccountService 调用这些函数，前端账号弹窗经 Wails 绑定间接使用。
// 边界：只编排接口调用与会话维护；输入格式以服务端校验为准，不在这里重复密码策略。

import (
	"context"
	"errors"
	"strings"

	systemAPI "DysonSphereBox/apiDefinition/system"
	"DysonSphereBox/core/request"
)

// Captcha 获取一次性验证码。
// 职责：请求公开验证码接口。
// 使用：账号弹窗打开、切换模式或提交失败后刷新验证码。
// 边界：不携带 token。
func Captcha(ctx context.Context) (*systemAPI.AccountCaptcha, error) {
	captcha, err := accountRequest[systemAPI.AccountCaptcha](ctx, systemAPI.CaptchaAPI, request.Input{})
	if err != nil {
		return nil, err
	}
	return &captcha, nil
}

// DefaultAvatars 获取服务端维护的官方默认头像列表。
// 使用：账号服务在注册或资料编辑进入时调用。
// 边界：公开接口失败直接返回错误，成功时过滤 ID 或 URL 为空的条目并保持服务端顺序。
func DefaultAvatars(ctx context.Context) ([]systemAPI.AccountDefaultAvatar, error) {
	data, err := accountRequest[systemAPI.AccountDefaultAvatarsData](ctx, systemAPI.DefaultAvatarsAPI, request.Input{})
	if err != nil {
		return nil, err
	}
	avatars := make([]systemAPI.AccountDefaultAvatar, 0, len(data.List))
	for _, avatar := range data.List {
		if strings.TrimSpace(avatar.ID) == "" || strings.TrimSpace(avatar.URL) == "" {
			continue
		}
		avatars = append(avatars, avatar)
	}
	return avatars, nil
}

// Register 注册账号。
// 职责：转发注册请求并返回新建用户。
// 使用：账号弹窗注册模式提交时调用。
// 边界：注册成功不会登录，也不保存 token。
func Register(ctx context.Context, payload systemAPI.AccountRegisterRequest) (*systemAPI.AccountUser, error) {
	payload.Email = normalizeEmail(payload.Email)
	payload.EmailCode = strings.TrimSpace(payload.EmailCode)
	payload.HeaderImg = strings.TrimSpace(payload.HeaderImg)
	if err := validateEmailCode(payload.Email, payload.EmailCode); err != nil {
		return nil, err
	}
	data, err := accountRequest[systemAPI.AccountRegisterData](ctx, systemAPI.RegisterAPI, request.Input{Payload: payload})
	if err != nil {
		return nil, err
	}
	return &data.User, nil
}

// Login 使用用户名或盒子账号已验证邮箱和密码登录。
// 职责：归一化登录标识，校验必填项后请求登录并返回不含 token 的会话快照。
// 使用：账号弹窗通过 AccountService.Login 提交，密码保持原样。
// 边界：缺少账号或密码时在切换会话前返回脱敏提示，后端保存 token 失败视为登录失败。
func Login(ctx context.Context, payload systemAPI.AccountLoginRequest) (*systemAPI.AccountLoginResult, error) {
	payload.Username = strings.TrimSpace(payload.Username)
	if payload.Username == "" || payload.Password == "" {
		return nil, &accountRequestError{Reason: systemAPI.AccountReasonInvalidRequest, Message: "请输入用户名或邮箱及密码。"}
	}
	if strings.Contains(payload.Username, "@") {
		payload.Username = normalizeEmail(payload.Username)
	}
	data, err := accountRequest[systemAPI.AccountLoginData](ctx, systemAPI.LoginAPI, request.Input{Payload: payload})
	if err != nil {
		return nil, err
	}
	return &systemAPI.AccountLoginResult{
		User:               data.User,
		ExpiresAt:          data.ExpiresAt,
		NeedChangePassword: data.NeedChangePassword,
		// 登录已建立 token 主体和用户缓存，直接附带本地快照，前端无需再点一次头像或额外请求资料。
		Session: SessionState(),
	}, nil
}

// CurrentUser 获取当前登录用户。
// 职责：携带 token 请求当前用户信息。
// 使用：启动恢复会话、登录后拉取资料时调用。
// 边界：401 时会话已在 request 中清除。
func CurrentUser(ctx context.Context) (*systemAPI.AccountUser, error) {
	data, err := accountRequest[systemAPI.AccountCurrentUserData](ctx, systemAPI.CurrentUserAPI, request.Input{})
	if err != nil {
		return nil, err
	}
	return &data.UserInfo, nil
}

// SetSelfInfo 修改当前用户资料。
// 职责：转发资料修改请求。
// 使用：账号资料编辑时调用。
// 边界：nil 字段不更新，非 nil 空字符串清除头像和手机号；需要最新资料时由调用方重新获取。
func SetSelfInfo(ctx context.Context, payload systemAPI.AccountSelfInfoRequest) error {
	access, err := ServerRequests().Capture(systemAPI.SetSelfInfoAPI, "")
	if err != nil {
		return err
	}
	if _, err := accountRequest[struct{}](ctx, systemAPI.SetSelfInfoAPI, request.Input{Session: &access, Payload: payload}); err != nil {
		return err
	}
	return projectProfile(access, 0, func() { applySessionUserInfo(payload) })
}

// SetSelfSetting 覆盖保存个人界面配置。
// 职责：转发个人设置保存请求。
// 使用：需要保存账号级界面配置时调用。
// 边界：服务端整体覆盖，调用方负责先合并。
func SetSelfSetting(ctx context.Context, settings map[string]interface{}) error {
	if settings == nil {
		settings = map[string]interface{}{}
	}
	_, err := accountRequest[struct{}](ctx, systemAPI.SetSelfSettingAPI, request.Input{Payload: settings})
	return err
}

// ChangePassword 修改当前账号密码。
// 职责：转发改密请求，成功后清除强制改密状态。
// 使用：账号弹窗改密模式提交时调用。
// 边界：不自动注销；调用方按接口约定随后调用 Logout。
func ChangePassword(ctx context.Context, payload systemAPI.AccountChangePasswordRequest) error {
	if _, err := accountRequest[struct{}](ctx, systemAPI.ChangePasswordAPI, request.Input{Payload: payload}); err != nil {
		return err
	}
	return nil
}

// Logout 注销当前 token。
// 职责：请求服务端作废 token，并无论结果如何清除本地会话。
// 使用：用户退出登录或改密后调用。
// 边界：未持有 token 时只清除本地状态；服务端请求失败时仍返回该错误供界面提示。
func Logout(ctx context.Context) error {
	access, err := ServerRequests().Capture(systemAPI.LogoutAPI, "")
	if errors.Is(err, errLogoutWithoutToken) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = accountRequest[struct{}](ctx, systemAPI.LogoutAPI, request.Input{Session: &access})
	return err
}
