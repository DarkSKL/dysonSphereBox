package chronicle

// 文件职责：编排星纪同步策略（本地缓存冷却、托管平台回退、开发期 git 引用）。
// 使用：由 service/system/chronicle.go 调用，对外提供 GetCached 与 Sync 两个稳定入口。
// 边界：不直接操作数据库或发送 Wails 事件；网络失败时优先保留本地缓存而非清空已有数据。

import (
	"context"
	"errors"
	"fmt"
	"time"

	systemAPI "DysonSphereBox/apiDefinition/system"
	"DysonSphereBox/core"
)

// GetCached 读取本地已落盘的星纪缓存快照。
// 职责：供前端进入页面时先于远端请求快速恢复最近同步结果。
// 使用：ChronicleService.GetCachedChronicle 调用。
// 边界：无缓存时返回 (nil, nil)，由前端回退显示打包期快照。
func GetCached() (*Snapshot, error) {
	return LoadCache()
}

// Sync 执行一次星纪同步并返回主分支快照。
// 职责：非强制刷新且本地缓存仍在冷却期内直接复用缓存，否则按配置顺序尝试各平台。
// 使用：ChronicleService.SyncChronicle 在页面打开后台同步或用户手动点击刷新时调用。
// 边界：平台请求均失败后，开发态尝试本地 git，最后回退缓存或打包快照。
// 逻辑流：1. 读取本地缓存 => 2. 非强制且未过期直接返回 => 3. 依次请求托管平台 => 4. 开发态 Git 回退 => 5. 返回快照。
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

	channels, remoteErr := systemAPI.RepositoryChannels()
	if remoteErr == nil {
		snapshot, err := fetchRemoteHistory(ctx, channels, cached, LoadPersistedContributors(), newHistorySource)
		remoteErr = err
		if remoteErr == nil {
			_ = SaveCache(snapshot)
			updated := cached == nil || snapshot.LatestSHA != prevSHA || !sameTagRecords(cached.Tags, snapshot.Tags)
			return &SyncResult{
				Snapshot: snapshot,
				Source:   snapshot.Source,
				Updated:  updated,
			}, nil
		}
	}

	if devMode && len(channels) != 0 {
		devSnapshot, gitErr := FetchFromDevGit(ctx, channels[0])
		if gitErr == nil && devSnapshot != nil && !isOlderMirror(cached, devSnapshot) {
			_ = SaveCache(devSnapshot)
			updated := cached == nil || devSnapshot.LatestSHA != prevSHA || !sameTagRecords(cached.Tags, devSnapshot.Tags)
			return &SyncResult{
				Snapshot: devSnapshot,
				Source:   SourceGitRemote,
				Updated:  updated,
				Message:  "开发态已从本地 Git 主分支引用同步",
			}, nil
		}
	}

	if cached != nil {
		return &SyncResult{
			Snapshot: cached,
			Source:   SourceLocalCache,
			Updated:  false,
			Message:  fmt.Sprintf("远端同步暂不可用，已使用本地缓存：%v", remoteErr),
		}, nil
	}

	return &SyncResult{
		Source:  "",
		Updated: false,
		Message: fmt.Sprintf("远端同步暂不可用，已展示内嵌快照：%v", remoteErr),
	}, nil
}

// fetchRemoteHistory 职责：选择首个有效历史来源；使用：在线同步；边界：已知落后的镜像不覆盖已有快照。
func fetchRemoteHistory(ctx context.Context, channels []systemAPI.RepositoryChannel, cached *Snapshot, existing []ContributorRecord, newSource func(systemAPI.RepositoryChannel) (historySource, error)) (*Snapshot, error) {
	var failures error
	for _, channel := range channels {
		source, err := newSource(channel)
		if err == nil {
			var snapshot *Snapshot
			snapshot, err = source.fetch(ctx, cached, existing)
			if err == nil {
				if !isOlderMirror(cached, snapshot) {
					return snapshot, nil
				}
				err = errors.New("镜像还未同步到本地已有提交")
			}
		}
		failures = errors.Join(failures, fmt.Errorf("%s: %w", channel.ID, err))
	}
	if failures == nil {
		failures = errors.New("没有配置星纪历史渠道")
	}
	return nil, failures
}

// isOlderMirror 职责：识别落后的镜像；使用：缓存替换前；边界：只比较不同仓库的不同 HEAD。
func isOlderMirror(cached *Snapshot, candidate *Snapshot) bool {
	if cached == nil || cached.LatestSHA == candidate.LatestSHA ||
		(cached.Owner == candidate.Owner && cached.Repo == candidate.Repo) {
		return false
	}
	for _, commit := range cached.Commits {
		if commit.SHA == candidate.LatestSHA {
			return true
		}
	}
	if len(cached.Commits) == 0 || len(candidate.Commits) == 0 {
		return false
	}
	cachedTime, cachedErr := time.Parse(time.RFC3339, cached.Commits[len(cached.Commits)-1].Timestamp)
	candidateTime, candidateErr := time.Parse(time.RFC3339, candidate.Commits[len(candidate.Commits)-1].Timestamp)
	return cachedErr == nil && candidateErr == nil && candidateTime.Before(cachedTime)
}
