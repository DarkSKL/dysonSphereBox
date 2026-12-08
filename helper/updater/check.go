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

	selfupdate "github.com/creativeprojects/go-selfupdate"
)

// CheckAppUpdate 检查发布渠道中是否存在新版本。
// 职责：按优先级读取首个有匹配 Release 的渠道并判断新旧。
// 使用：由系统更新服务或设置页检查更新动作调用。
// 边界：当前渠道出错或没有适用 Release 时检查下一渠道，全部失败时返回聚合错误。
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
	selfupdate.Source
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

// checkChannels 职责：执行渠道回退；使用：CheckAppUpdate 调用；边界：全部渠道均确认无适用版本时返回空结果。
func checkChannels(ctx context.Context, channels []systemAPI.RepositoryChannel, newSource sourceFactory) (*CheckResult, error) {
	var failures error
	var emptyResult *CheckResult
	for _, channel := range channels {
		release, _, err := detectRelease(ctx, channel, 0, newSource)
		if err != nil {
			failures = errors.Join(failures, err)
			continue
		}
		result := buildCheckResult(channel.ID, release)
		if release != nil {
			return result, nil
		}
		if emptyResult == nil {
			emptyResult = result
		}
	}
	if failures != nil {
		return nil, failures
	}
	if emptyResult != nil {
		return emptyResult, nil
	}
	return nil, errors.New("没有配置应用更新渠道")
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
