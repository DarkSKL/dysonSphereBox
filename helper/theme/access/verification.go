package access

// 文件职责：复用赞助接口核验当前生效档位。使用：主窗口登录后和设计器启动、提交时。边界：不按金额、昵称、启动参数或本地程序是否存在放行。

import (
	"context"
	"errors"
	"strconv"

	api "DysonSphereBox/apiDefinition/sponsor"
	"DysonSphereBox/core"
	"DysonSphereBox/core/request"
	"DysonSphereBox/core/requestcache"
	"DysonSphereBox/helper/system/account"
	model "DysonSphereBox/model/theme"
	"gorm.io/gorm"
)

// Level 职责：依据当前已解锁的档位编号授予能力；使用：两个宿主在线核验；边界：1 可导入，2 起可设计，未生效或主体不符不授予任何资格。
func Level(value api.VerificationResult, subject string) int64 {
	m := value.Membership
	if value.UserID == 0 || strconv.FormatUint(value.UserID, 10) != subject || m.State != "unlocked" || !m.IsActive || m.Level < 1 {
		return 0
	}
	return m.Level
}

// Denied 职责：判断是否为明确的会话拒绝；使用：保留离线主题前；边界：网络、超时与 5xx 不撤销已有记录。
func Denied(err error) bool {
	if errors.Is(err, ErrChanged) {
		return true
	}
	d := request.Details(err)
	return d != nil && (d.Kind == request.Unauthorized || d.Kind == request.PasswordRequired || d.Kind == request.AuthRequired || d.Status == 403)
}

// VerifyMain 职责：通过当前进程已验证账号获取实时赞助结果；使用：主窗口；边界：在请求后重新捕获续期凭据，丢弃旧登录结果。
func VerifyMain(ctx context.Context) (server, subject, token string, level int64, err error) {
	gen, subject, server, _, _, _, ok := account.VerifiedSession()
	if !ok {
		err = errors.New("请先联网核验账号")
		return
	}
	key := account.ScopeKey(gen, subject, server)
	var result api.VerificationResult
	result, err = request.Do[api.VerificationResult](ctx, account.ServerRequests(), api.VerifyAPI, request.Input{SessionKey: key})
	if err != nil {
		return
	}
	current, user, base, credential, _, _, ok := account.VerifiedSession()
	if !ok || current != gen || subject != user || server != base {
		err = &request.Error{Kind: request.Stale}
		return
	}
	token, level = credential, Level(result, subject)
	return
}

// VerifyDesigner 职责：独立进程用受控数据库中的当前登录重新访问赞助接口；使用：打开画布、正式保存和定期复核。
// 边界：不初始化主窗会话，不向前端传递凭据，不接受从命令行提供的用户信息，不覆盖主进程的令牌。
// 逻辑流：1. 在短事务中取得同一账号信息 => 2. 直连原赞助接口 => 3. 复查本机登录后返回实际档位。
func VerifyDesigner(ctx context.Context, db *gorm.DB, session string) (int64, error) {
	var grant model.ThemePermit
	var token string
	if err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		grant, token, err = currentCredential(tx)
		if err != nil {
			return err
		}
		if grant.Level < 2 || grant.Session != session {
			return ErrChanged
		}
		return nil
	}); err != nil {
		return 0, err
	}
	client, err := core.NewServerClient(grant.Server)
	if err != nil {
		return 0, err
	}
	s := request.Session{Mode: api.VerifyAPI.Auth, Action: api.VerifyAPI.SessionAction, Subject: grant.Subject, Credential: token, Transport: client,
		Scope: requestcache.Scope{ID: grant.Session, Context: ctx}, Current: func() error { _, e := Current(db, grant.Session, 2); return e }}
	result, err := request.Do[api.VerificationResult](ctx, account.ServerRequests(), api.VerifyAPI, request.Input{Session: &s})
	if err != nil {
		return 0, err
	}
	if _, err = Current(db, grant.Session, 2); err != nil {
		return 0, err
	}
	return Level(result, grant.Subject), nil
}
