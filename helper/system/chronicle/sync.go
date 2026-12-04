package chronicle

// 文件职责：编排星纪双层同步策略（本地缓存冷却 -> Gitee 远端主分支 API -> 开发期 git origin/master 兜底）。
// 使用：由 service/system/chronicle.go 调用，对外提供 GetCached 与 Sync 两个稳定入口。
// 边界：不直接操作数据库或发送 Wails 事件；网络失败时优先保留本地缓存而非清空已有数据。

import (
	"context"
	"fmt"
	"time"

	"DysonSphereBox/core"
)

// GetCached 读取本地已落盘的星纪缓存快照。
// 职责：供前端进入页面时先于远端请求快速恢复最近同步结果。
// 使用：ChronicleService.GetCachedChronicle 调用。
// 边界：无缓存时返回 (nil, nil)，由前端回退显示打包期快照。
func GetCached() (*Snapshot, error) {
	return LoadCache()
}

// Sync 执行一次 Gitee 主分支星纪同步并返回最终快照。
// 职责：非强制刷新且本地缓存仍在冷却期内直接复用缓存；否则拉取 Gitee 远端主分支并在成功后刷新本地缓存。
// 使用：ChronicleService.SyncChronicle 在页面打开后台同步或用户手动点击刷新时调用。
// 边界：开发态未打包时若 Gitee 匿名 API 限流，自动回退读取本地 git 的 origin/master；离线或失败时若有旧缓存则降级返回旧缓存。
// 逻辑流：1. 读取本地缓存 => 2. 非强制且未过期直接返回 => 3. 请求 Gitee API v5 => 4. 失败时开发态尝试 git origin/master => 5. 落盘并返回结果。
func Sync(ctx context.Context, force bool) (*SyncResult, error) {
	cached, _ := LoadCache()
	devMode := isDevBuild()

	// 已打包正式版在冷却期内复用本地缓存，避免高频切换页面触发 Gitee 限流；
	// 若缓存中存在尚未落盘的头像地址，静默补拉并回写本地缓存，不额外消耗 Gitee API 配额。
	// 开发态未打包时直接拉取主分支，保证本地/远端变更即时可见。
	if !force && !devMode && isCacheFresh(cached, defaultCacheTTL) {
		if HasUnfetchedAvatarURL(cached.Contributors) {
			avatarClient := core.NewHTTPStandardClient(8 * time.Second)
			ResolveMissingContributorAvatars(ctx, avatarClient, cached.Contributors)
			_ = SaveCache(cached)
		}
		return &SyncResult{
			Snapshot: cached,
			Source:   SourceLocalCache,
			Updated:  false,
		}, nil
	}

	prevSHA := ""
	if cached != nil {
		prevSHA = cached.LatestSHA
	}

	snapshot, giteeErr := FetchFromGitee(ctx)
	if giteeErr == nil && snapshot != nil {
		_ = SaveCache(snapshot)
		return &SyncResult{
			Snapshot: snapshot,
			Source:   SourceGiteeAPI,
			Updated:  snapshot.LatestSHA != prevSHA || cached == nil,
		}, nil
	}

	if devMode {
		devSnapshot, gitErr := FetchFromDevGit(ctx, true)
		if gitErr == nil && devSnapshot != nil {
			_ = SaveCache(devSnapshot)
			return &SyncResult{
				Snapshot: devSnapshot,
				Source:   SourceGitRemote,
				Updated:  devSnapshot.LatestSHA != prevSHA || cached == nil,
				Message:  "开发态已从 Gitee 远端主分支（origin/master）同步",
			}, nil
		}
	}

	if cached != nil {
		return &SyncResult{
			Snapshot: cached,
			Source:   SourceLocalCache,
			Updated:  false,
			Message:  fmt.Sprintf("远端同步暂不可用，已使用本地缓存：%v", giteeErr),
		}, nil
	}

	return &SyncResult{
		Source:  "",
		Updated: false,
		Message: fmt.Sprintf("远端同步暂不可用，已展示内嵌快照：%v", giteeErr),
	}, nil
}
