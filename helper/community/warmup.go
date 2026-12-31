package community

// 文件职责：协调可信账号会话的引导预热。
// 使用：应用启动后创建观察者，关闭应用时取消并等待退出。
// 边界：只复用现有请求层，单项失败静默结束，并发请求从属于原会话。

import (
	"context"
	"time"

	forumAPI "DysonSphereBox/apiDefinition/forum"
	"DysonSphereBox/helper/system/account"
)

// warmupSession 职责：标记当前可预热的作用域；使用：观察者去重；边界：不保存凭据。
type warmupSession struct {
	key string
	ctx context.Context
}

// StartWarmup 职责：启动社区会话观察者；使用：应用基础设施就绪时调用；边界：返回的关闭函数取消并等待当前工作结束。
func StartWarmup(parent context.Context) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		watchWarmup(ctx, account.VerifiedSessionChanges, captureWarmupSession, warmCommunity)
	}()
	return func() {
		cancel()
		<-done
	}
}

// captureWarmupSession 职责：为预热固定当前账号作用域；使用：可信会话观察者；边界：不返回令牌。
func captureWarmupSession() warmupSession {
	generation, subject, server, _, ctx, _, ok := account.VerifiedSession()
	if !ok {
		return warmupSession{}
	}
	return warmupSession{key: account.ScopeKey(generation, subject, server), ctx: ctx}
}

// watchWarmup 职责：每个可信作用域启动一次预热；使用：唯一后台观察者；边界：旧任务结束后才能启动新会话工作。
func watchWarmup(ctx context.Context, changes func() <-chan struct{}, capture func() warmupSession, run func(context.Context, warmupSession)) {
	var previous warmupSession
	for ctx.Err() == nil {
		changed := changes()
		session := capture()
		if session.ctx != nil && session.ctx.Err() == nil && session != previous {
			previous = session
			work, cancel := context.WithCancel(ctx)
			stop := context.AfterFunc(session.ctx, cancel)
			run(work, session)
			stop()
			cancel()
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return
		}
	}
}

// warmCommunity 职责：预热会话引导；使用：验证会话建立后；边界：登录引导复用同一请求。
func warmCommunity(ctx context.Context, session warmupSession) {
	timer := time.NewTimer(400 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return
	case <-timer.C:
	}
	_, _ = QueryBootstrap(ctx, forumAPI.SessionRequest{SessionKey: session.key})
}
