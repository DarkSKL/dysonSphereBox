package account

// 文件职责：捕获请求凭据并串行接纳账号响应。
// 使用：账号HTTP请求及公告复用这里的同步边界。
// 边界：token仅留Go内存；失效请求只能触达原目标，不可提交新会话副作用。

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	api "DysonSphereBox/apiDefinition"
	systemAPI "DysonSphereBox/apiDefinition/system"
	systemConstant "DysonSphereBox/constant/system"
	"DysonSphereBox/core"
	"DysonSphereBox/core/diagnostics"
	"DysonSphereBox/core/request"
)

// requestSnapshot 职责：保存请求发起时的目标、凭据、代次和取消信号；使用：HTTP全生命周期；边界：字段不返回Wails。
type requestSnapshot struct {
	generation uint64
	token      string
	tokenReady bool
	client     *core.HTTPClient
	ctx        context.Context
	detached   bool
	// verified 让可信业务响应也受改密引起的上下文更换约束。
	verified bool
}

// captureRequestLocked 职责：原子捕获凭据；使用：持会话锁的认证/注销流程；边界：只初始化取消上下文。
func captureRequestLocked() requestSnapshot {
	token, ready := tokenLocked()
	if sessionMutationState.ctx == nil {
		sessionMutationState.ctx, sessionMutationState.cancel = context.WithCancel(context.Background())
	}
	return requestSnapshot{generation: sessionMutationState.generation, token: token, tokenReady: ready, client: core.GLOBAL.ServerClient, ctx: sessionMutationState.ctx}
}

// captureRequest 职责：取得不可变请求快照；使用：普通账号请求；边界：不更改代次。
func captureRequest() requestSnapshot {
	sessionMutationState.Lock()
	defer sessionMutationState.Unlock()
	if sessionMutationState.stopping {
		return requestSnapshot{}
	}
	return captureRequestLocked()
}

// ensureRequestCurrent 职责：拒绝已退出、切号或切服请求的迟到结果；使用：账号响应准备返回前；边界：注销请求只允许触达固定旧凭据。
func ensureRequestCurrent(s requestSnapshot, action api.SessionAction) error {
	if s.detached {
		return nil
	}
	sessionMutationState.Lock()
	defer sessionMutationState.Unlock()
	// 身份复验自身可能开启改密门槛。此时代次用于作废媒体 URL，账号上下文仍属于同一次登录。
	verifySameLogin := action == api.SessionVerify && s.ctx == sessionMutationState.ctx
	if sessionMutationState.stopping || (!verifySameLogin && sessionMutationState.generation != s.generation) || core.GLOBAL.ServerClient != s.client ||
		(s.verified && sessionMutationState.verifiedCtx != s.ctx) {
		return errors.New("账号会话或服务器已切换，已丢弃旧响应。")
	}
	return nil
}

// beginLoginRequest 职责：开始登录并捕获同一代次目标；使用：Login发送前；边界：先清旧会话，失败不恢复旧账号。
func beginLoginRequest() (requestSnapshot, error) {
	sessionMutationState.Lock()
	if err := clearSessionLocked(); err != nil {
		sessionMutationState.Unlock()
		return requestSnapshot{}, err
	}
	snapshot := captureRequestLocked()
	sessionMutationState.Unlock()
	notifySessionCleared()
	return snapshot, nil
}

// beginLogoutRequest 职责：立即清本机会话并保留原token注销；使用：Logout发送前；边界：响应不会再作用于任何新会话。
func beginLogoutRequest() (requestSnapshot, error) {
	sessionMutationState.Lock()
	if sessionMutationState.stopping {
		sessionMutationState.Unlock()
		return requestSnapshot{}, errors.New("客户端正在关闭")
	}
	snapshot := captureRequestLocked()
	if err := clearSessionLocked(); err != nil {
		sessionMutationState.Unlock()
		return requestSnapshot{}, err
	}
	snapshot.ctx = context.Background()
	snapshot.detached = true
	sessionMutationState.Unlock()
	emitSessionChange(systemConstant.AccountSessionChangeCleared, "账号已退出登录。")
	notifySessionCleared()
	return snapshot, nil
}

// acceptAccountResponse 职责：原子提交当前请求的续期、鉴权及可信用户；使用：完整解析响应后；边界：同代次旧凭据只能返回结果，不覆盖较新凭据。
func acceptAccountResponse(s requestSnapshot, update request.AuthUpdate, action api.SessionAction, user *systemAPI.AccountUser, loginToken string, password *bool) error {
	if s.detached {
		return nil
	}
	sessionMutationState.Lock()
	if sessionMutationState.stopping || sessionMutationState.generation != s.generation || core.GLOBAL.ServerClient != s.client ||
		(s.verified && (s.ctx == nil || sessionMutationState.verifiedCtx != s.ctx)) {
		sessionMutationState.Unlock()
		return &request.Error{Kind: request.Stale}
	}
	currentCredential := sessionMutationState.tokenLoaded && sessionMutationState.cachedToken == s.token
	previousCredential := s.token != "" && sessionMutationState.previousToken == s.token
	requiresCredential := user != nil || update.NeedPassword || (action == api.SessionChangePassword && update.Success)
	if !currentCredential && (update.Unauthorized || (!previousCredential && requiresCredential)) {
		sessionMutationState.Unlock()
		return &request.Error{Kind: request.Stale}
	}
	if user != nil && sessionMutationState.subject != "" && sessionMutationState.subject != strconv.FormatUint(uint64(user.ID), 10) {
		sessionMutationState.Unlock()
		return errors.New("账号验证主体与当前会话不匹配。")
	}
	if update.Unauthorized {
		err := clearSessionLocked()
		if err != nil {
			// 服务端已拒绝凭据。保留落库错误供重试，但立即撤销已验证业务权限。
			sessionMutationState.generation++
			invalidateLocked()
		}
		sessionMutationState.Unlock()
		if err == nil {
			emitSessionChange(systemConstant.AccountSessionChangeExpired, update.Message)
			notifySessionCleared()
		}
		return err
	}
	previousSubject := sessionMutationState.subject
	previousPassword := needPasswordLocked()
	if action == api.SessionLogin {
		if loginToken == "" {
			sessionMutationState.Unlock()
			return errors.New("服务器未返回登录凭据")
		}
		if err := saveTokenValue(loginToken); err != nil {
			sessionMutationState.Unlock()
			return err
		}
	} else if currentCredential && update.Refreshed != "" && update.Refreshed != s.token {
		if err := saveTokenValue(update.Refreshed); err != nil {
			sessionMutationState.Unlock()
			return err
		}
		sessionMutationState.previousToken = s.token
	}
	switch {
	case update.NeedPassword:
		setNeedChangePassword(true)
	case password != nil:
		setNeedChangePassword(*password)
	case update.Success && action == api.SessionChangePassword:
		setNeedChangePassword(false)
		sessionMutationState.subject = ""
	}
	// 可信主体与资料一同生效，连接观察者醒来时读到的是完整快照。
	if user != nil {
		setSessionUser(user)
		if user.ID != 0 {
			sessionMutationState.subject = strconv.FormatUint(uint64(user.ID), 10)
		}
	}
	passwordRequired := needPasswordLocked()
	subject := sessionMutationState.subject
	if action != api.SessionLogin && !previousPassword && passwordRequired {
		// 作废改密前签出的媒体 URL 与同代次旧凭据。
		sessionMutationState.generation++
		sessionMutationState.previousToken = ""
	}
	if previousSubject != subject || previousPassword != passwordRequired {
		signalVerifiedChangeLocked()
	}
	sessionMutationState.Unlock()
	switch {
	case !previousPassword && passwordRequired:
		emitSessionChange(systemConstant.AccountSessionChangePasswordRequired, "请先修改账号密码。")
	case subject != "" && !passwordRequired && (previousSubject == "" || previousPassword):
		emitSessionChange(systemConstant.AccountSessionChangeVerified, "账号身份已验证。")
	}
	return nil
}

// AccountAIBaseURL 职责：提供当前账号推理前缀；使用：设置回显；边界：实际发送仍须在同一会话快照中重新验证。
func AccountAIBaseURL() string {
	sessionMutationState.Lock()
	defer sessionMutationState.Unlock()
	base, _ := accountAIBaseURL(core.GLOBAL.ServerClient)
	return base
}

// AccountAIDataSession 职责：捕获账号 AI JSON 请求的作用域；使用：共享请求适配器；边界：禁止匿名和向非回环 HTTP 地址发送凭据。
func AccountAIDataSession(desc *api.ApiDesc) (request.Session, error) {
	session, err := captureServerSession(desc, "")
	if err != nil {
		return request.Session{}, err
	}
	if session.Credential == "" {
		return request.Session{}, &request.Error{Kind: request.AuthRequired}
	}
	if _, err := accountAIBaseURL(session.Transport.(*core.HTTPClient)); err != nil {
		return request.Session{}, err
	}
	return session, nil
}

// AccountAITransport 职责：固定当前登录会话与推理终点；使用：已有调用方按请求发送；边界：会话或目标无效时闭锁。
func AccountAITransport() func(*http.Request) (*http.Response, error) {
	_, send, err := AccountAIConnection()
	if err != nil {
		return func(*http.Request) (*http.Response, error) { return nil, err }
	}
	return send
}

// AccountAIConnection 职责：同时获取推理前缀和绑定本次登录代次的传输；使用：会话启动时捕获，工具续轮复用。
// 边界：每轮使用同一会话最新的凭据；过期、切号、切服以及任意重定向均不能转发凭据。
func AccountAIConnection() (string, func(*http.Request) (*http.Response, error), error) {
	snapshot := captureRequest()
	if snapshot.token == "" || snapshot.ctx == nil || snapshot.ctx.Err() != nil {
		return "", nil, accountAIError("请先登录 DysonSphereBox 账号")
	}
	base, err := accountAIBaseURL(snapshot.client)
	if err != nil {
		return "", nil, err
	}
	endpoint := strings.TrimRight(snapshot.client.BaseURL(), "/") + systemAPI.AccountAICompletionPath
	return base, func(req *http.Request) (*http.Response, error) {
		if req == nil || req.URL == nil || req.Method != http.MethodPost || req.URL.Opaque != "" || req.URL.String() != endpoint ||
			(req.Host != "" && req.Host != req.URL.Host) {
			return nil, accountAIError("账号模型请求地址无效")
		}
		return snapshot.sendAIRequest(req)
	}, nil
}

// accountAIError 职责：保存可展示的账号传输错误；使用：模型客户端与 Wails 请求层；边界：只构造固定中文提示。
type accountAIError string

// Error 职责：读取失败文案；使用：Go 错误通道；边界：不包含远端响应。
func (e accountAIError) Error() string { return string(e) }

// PlainMessage 职责：标记经审查的传输提示；使用：模型客户端；边界：不包含 URL、原始错误或凭据。
func (e accountAIError) PlainMessage() string { return string(e) }

// accountAIBaseURL 职责：验证并拼装账号 AI 接口前缀；使用：已捕获的服务器客户端；边界：非回环地址强制 HTTPS。
func accountAIBaseURL(client *core.HTTPClient) (string, error) {
	base := strings.TrimRight(client.BaseURL(), "/")
	parsed, err := url.Parse(base)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" ||
		(parsed.Scheme != "https" && (parsed.Scheme != "http" || (parsed.Hostname() != "127.0.0.1" && !strings.EqualFold(parsed.Hostname(), "localhost")))) {
		return "", accountAIError("账号 AI 服务器地址无效，请检查盒子服务器设置")
	}
	return base + systemAPI.AccountAIPath, nil
}

// sendAIRequest 职责：发送同一会话的推理、接纳续期，并让读取随会话结束而取消；使用：固定终点校验通过后调用。
// 边界：不会把标准 HTTP 错误或响应头返回给前端；新旧凭据替换由会话状态机裁决。
func (s requestSnapshot) sendAIRequest(req *http.Request) (*http.Response, error) {
	const stale = accountAIError("账号会话或服务器已切换，请重试")
	sessionMutationState.Lock()
	if sessionMutationState.stopping || s.generation != sessionMutationState.generation ||
		s.client != core.GLOBAL.ServerClient || s.ctx.Err() != nil {
		sessionMutationState.Unlock()
		return nil, stale
	}
	s.token, _ = tokenLocked()
	needPassword := needPasswordLocked()
	sessionMutationState.Unlock()
	if s.token == "" {
		return nil, accountAIError("请先登录 DysonSphereBox 账号")
	}
	if needPassword {
		return nil, accountAIError("请先修改账号密码")
	}

	ctx, cancel := context.WithCancel(diagnostics.WithoutTransportErrorDetails(req.Context()))
	stop := context.AfterFunc(s.ctx, cancel)
	release := func() { stop(); cancel() }
	if s.ctx.Err() != nil {
		release()
		return nil, stale
	}
	req = req.Clone(ctx)
	req.Header.Del(systemAPI.AccountTokenHeader)
	req.Header.Set("Authorization", "Bearer "+s.token)
	resp, err := s.client.DoStreamNoRedirect(req)
	if err != nil {
		release()
		if s.ctx.Err() != nil {
			return nil, stale
		}
		return nil, err
	}
	if ensureRequestCurrent(s, api.SessionUnchanged) != nil {
		_ = resp.Body.Close()
		release()
		return nil, stale
	}
	status := resp.StatusCode
	update := request.AuthUpdate{
		Unauthorized: status == http.StatusUnauthorized,
		NeedPassword: status == http.StatusConflict,
		Message:      "登录已失效，请重新登录。",
	}
	success := status >= 200 && status < 300
	if success || update.NeedPassword {
		update.Refreshed = resp.Header.Get(systemAPI.AccountNewTokenHeader)
	}
	if update.Unauthorized || update.NeedPassword || update.Refreshed != "" {
		if err := acceptAccountResponse(s, update, api.SessionUnchanged, nil, "", nil); err != nil {
			_ = resp.Body.Close()
			release()
			if detail := request.Details(err); detail != nil && detail.Kind == request.Stale {
				return nil, stale
			}
			return nil, accountAIError("更新账号会话失败，请重新登录")
		}
	}
	resp.Body = &accountAIResponseBody{ReadCloser: resp.Body, snapshot: s, release: release, checkSession: success}
	return resp, nil
}

// accountAIResponseBody 职责：绑定流的读取和关闭到原登录会话；使用：HTTP 传输返回后；边界：旧流无法交付切号后的数据。
type accountAIResponseBody struct {
	io.ReadCloser
	snapshot     requestSnapshot
	release      func()
	checkSession bool
}

// Read 职责：读取流并检查当前会话；使用：SSE 或 JSON 解码；边界：会话切换后的迟到数据丢弃。
func (b *accountAIResponseBody) Read(data []byte) (int, error) {
	n, err := b.ReadCloser.Read(data)
	if b.checkSession && ensureRequestCurrent(b.snapshot, api.SessionUnchanged) != nil {
		return 0, accountAIError("账号会话或服务器已切换，请重试")
	}
	return n, err
}

// Close 职责：释放 HTTP 响应和取消回调；使用：结束读取时；边界：不取消其他请求。
func (b *accountAIResponseBody) Close() error {
	defer b.release()
	return b.ReadCloser.Close()
}
