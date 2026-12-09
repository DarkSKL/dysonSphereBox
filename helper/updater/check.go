package updater

// 文件职责：实现应用自更新的远端版本检查流程。
// 使用：系统更新服务在用户检查更新或页面初始化时调用 CheckAppUpdate。
// 边界：只读取远端 Release 元数据，不下载资产、不替换可执行文件，也不记录服务层日志。

import (
	systemAPI "DysonSphereBox/apiDefinition/system"
	"DysonSphereBox/core"
	updaterClient "DysonSphereBox/helper/updater/client"
	updaterRelease "DysonSphereBox/helper/updater/release"
	"context"
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"time"

	selfupdate "github.com/creativeprojects/go-selfupdate"
)

// CheckAppUpdate 检查发布渠道中是否存在新版本。
// 职责：并发读取渠道发布并选出最新版。
// 使用：由系统更新服务或设置页检查更新动作调用。
// 边界：有效发布出现后限制同伴等待；全部无有效发布时保留各渠道错误。
func CheckAppUpdate(ctx context.Context) (*CheckResult, error) {
	channels, err := systemAPI.RepositoryChannels()
	if err != nil {
		return nil, err
	}
	return checkChannels(ctx, channels, updaterClient.NewSource)
}

// sourceFactory 职责：创建指定渠道的附件源；使用：检查与下载准备；边界：网络请求由后续检测发起。
type sourceFactory func(string) (selfupdate.Source, error)

// selectedReleaseSource 职责：将候选限制为用户确认的发布记录；使用：下载前重查；边界：附件仍由原始渠道缓存与下载。
type selectedReleaseSource struct {
	// Source 职责：提供完整元数据和附件能力；使用：发布筛选与下载；边界：缓存仍归原始源所有。
	selfupdate.Source
	// id 职责：保存用户确认的记录 ID；使用：筛选发布；边界：只在当前渠道内有意义。
	id int64
}

// ListReleases 职责：读取并筛选发布记录；使用：更新库重新检测受确认的记录；边界：仍使用库的稳定版和校验清单判断。
func (selection selectedReleaseSource) ListReleases(ctx context.Context, repository selfupdate.Repository) ([]selfupdate.SourceRelease, error) {
	releases, err := selection.Source.ListReleases(ctx, repository)
	if err != nil {
		return nil, err
	}
	for _, release := range releases {
		if release.GetID() == selection.id {
			return []selfupdate.SourceRelease{release}, nil
		}
	}
	return nil, nil
}

// checkChannels 职责：按生产时限择优检查；使用：CheckAppUpdate 调用；边界：宽限仅在收到有效发布后生效。
func checkChannels(ctx context.Context, channels []systemAPI.RepositoryChannel, newSource sourceFactory) (*CheckResult, error) {
	return checkChannelsWithGrace(ctx, channels, newSource, appUpdatePeerGraceTimeout)
}

// 职责：传递单渠道检测结果；使用：检查协程向收集循环写入；边界：下标始终对应原始清单。
type channelCheckOutcome struct {
	// index 职责：定位结果所属渠道；使用：平局优先级和错误排序；边界：与完成顺序无关。
	index int
	// release 职责：保存适用发布；使用：版本比较；边界：空值表示没有适用版本或检测失败。
	release *selfupdate.Release
	// err 职责：保存检测失败原因；使用：无获胜版本时聚合；边界：失败不启动宽限。
	err error
}

// 职责：并发收集发布；使用：应用检查及定时测试；边界：完成、取消或宽限到期后立即结束等待。
// 逻辑流：1. 并行查各渠道 => 2. 比较有效发布并开启一次宽限 => 3. 返回胜出版本、按顺序聚合的错误或空结果。
func checkChannelsWithGrace(ctx context.Context, channels []systemAPI.RepositoryChannel, newSource sourceFactory, graceTimeout time.Duration) (*CheckResult, error) {
	if len(channels) == 0 {
		return nil, errors.New("没有配置应用更新渠道")
	}
	peerCtx, cancelPeers := context.WithCancel(ctx)
	defer cancelPeers()
	outcomes := make(chan channelCheckOutcome, len(channels))
	for index, channel := range channels {
		go func() {
			release, _, err := detectRelease(peerCtx, channel, 0, newSource)
			outcomes <- channelCheckOutcome{index: index, release: release, err: err}
		}()
	}

	failures := make([]error, len(channels))
	emptyIndex := len(channels)
	var best channelCheckOutcome
	var grace <-chan time.Time
collect:
	for pending := len(channels); pending > 0; pending-- {
		select {
		case outcome := <-outcomes:
			switch {
			case outcome.err != nil:
				failures[outcome.index] = outcome.err
			case outcome.release == nil:
				emptyIndex = min(emptyIndex, outcome.index)
			default:
				if best.release == nil && pending > 1 {
					timer := time.NewTimer(graceTimeout)
					defer timer.Stop()
					grace = timer.C
				}
				comparison := updaterRelease.Compare(outcome.release, best.release)
				if best.release == nil || comparison > 0 || (comparison == 0 && outcome.index < best.index) {
					best = outcome
				}
			}
		case <-grace:
			cancelPeers()
			break collect
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if best.release != nil {
		return buildCheckResult(channels[best.index].ID, best.release), nil
	}
	if err := errors.Join(failures...); err != nil {
		return nil, err
	}
	return buildCheckResult(channels[emptyIndex].ID, nil), nil
}

// detectRelease 职责：在一个仓库查找最新或指定版本；使用：检查与下载准备；边界：附件源与检测返回的 Release 必须配对。
func detectRelease(ctx context.Context, channel systemAPI.RepositoryChannel, releaseID int64, newSource sourceFactory) (*selfupdate.Release, selfupdate.Source, error) {
	source, err := newSource(channel.ID)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", channel.ID, err)
	}
	detectionSource := source
	if releaseID != 0 {
		detectionSource = selectedReleaseSource{Source: source, id: releaseID}
	}
	client, err := selfupdate.NewUpdater(selfupdate.Config{
		Source: detectionSource, Validator: &selfupdate.ChecksumValidator{UniqueFilename: appUpdateChecksum},
	})
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", channel.ID, err)
	}
	checkCtx, cancel := context.WithTimeout(ctx, appUpdateCheckTimeout)
	defer cancel()
	repository := updaterRelease.Repository(channel.Owner, channel.Repo)
	release, found, err := client.DetectLatest(checkCtx, repository)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", channel.ID, err)
	}
	if !found {
		return nil, source, nil
	}
	return release, source, nil
}

// buildCheckResult 职责：统一前端版本展示契约；使用：检查与下载成功时；边界：允许渠道暂无 Release。
func buildCheckResult(channel string, release *selfupdate.Release) *CheckResult {
	result := &CheckResult{Channel: channel, CurrentVersion: core.Version, OS: runtime.GOOS, Arch: runtime.GOARCH}
	if release == nil {
		return result
	}
	result.LatestVersion = release.Version()
	result.ReleaseID = strconv.FormatInt(release.ReleaseID, 10)
	result.AssetName = release.AssetName
	result.AssetURL = release.AssetURL
	result.ReleaseName = release.Name
	result.ReleaseNotes = release.ReleaseNotes
	result.ReleaseURL = release.URL
	result.PublishedAt = updaterRelease.FormatTime(release.PublishedAt)
	result.HasUpdate = updaterRelease.IsNewer(release, core.Version)
	return result
}
