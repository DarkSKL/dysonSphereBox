package updater

// 文件职责：检查新版本并准备经过校验的更新文件。
// 使用：系统更新服务调用 PrepareAppUpdate，保存返回的安装准备结果。
// 边界：准备期间不替换当前程序；实际替换由服务在应用退出时交接。

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"

	systemAPI "DysonSphereBox/apiDefinition/system"
	updaterApply "DysonSphereBox/helper/updater/apply"
	updaterClient "DysonSphereBox/helper/updater/client"
	"DysonSphereBox/helper/updater/progress"
	"github.com/Masterminds/semver/v3"
	selfupdate "github.com/creativeprojects/go-selfupdate"
)

// ErrUpdateInProgress 职责：标识下载准备仍在执行；使用：服务和关闭钩子识别忙碌状态；边界：不用于助手交接失败。
var ErrUpdateInProgress = errors.New("更新包正在下载或校验，请完成后再退出")

// 职责：定位发布标签的版本起点；使用：备用渠道兼容更新库可识别的标签前缀；边界：余下文本仍须完整通过语义化版本解析。
var releaseVersionStart = regexp.MustCompile(`\d+\.\d+\.\d+`)

// PrepareAppUpdate 职责：下载并校验用户确认的版本；使用：系统更新服务调用；边界：备用渠道只尝试该版本。
func PrepareAppUpdate(ctx context.Context, channelID string, releaseID string, version string, report progress.Reporter) (*UpdateResult, *updaterApply.PreparedUpdate, error) {
	channels, err := systemAPI.RepositoryChannels()
	if err != nil {
		return nil, nil, err
	}
	return prepareAppUpdate(ctx, channels, channelID, releaseID, version, report, updaterClient.NewSource, selfupdate.ExecutablePath)
}

// 职责：将候选限制为用户确认的语义化版本；使用：备用渠道检测；边界：附件仍由原始渠道提供。
type versionMatchingReleaseSource struct {
	// Source 职责：提供原始列表与附件；使用：过滤器委托访问；边界：不跨渠道复用缓存。
	selfupdate.Source
	// version 职责：保存确认的版本；使用：比较发布标签；边界：保留构建元数据以区分不同产物。
	version *semver.Version
}

// ListReleases 职责：筛选同版本发布；使用：备用渠道更新检测；边界：草稿、预发布和平台适配仍由更新库判断。
func (selection versionMatchingReleaseSource) ListReleases(ctx context.Context, repository selfupdate.Repository) ([]selfupdate.SourceRelease, error) {
	releases, err := selection.Source.ListReleases(ctx, repository)
	if err != nil {
		return nil, err
	}
	matches := make([]selfupdate.SourceRelease, 0, 1)
	for _, release := range releases {
		if release == nil {
			continue
		}
		name := release.GetTagName()
		start := releaseVersionStart.FindStringIndex(name)
		if start == nil {
			continue
		}
		tag, err := semver.NewVersion(name[start[0]:])
		if err == nil && tag.Equal(selection.version) && tag.Metadata() == selection.version.Metadata() {
			matches = append(matches, release)
		}
	}
	return matches, nil
}

// 职责：依次准备首选和同版本镜像资产；使用：应用更新与本地测试；边界：各渠道拥有独立下载期限。
// 逻辑流：1. 验证确认参数 => 2. 首选渠道按 ID 查找 => 3. 失败后按版本查备用渠道 => 4. 下载校验并返回实际来源或聚合错误。
func prepareAppUpdate(ctx context.Context, channels []systemAPI.RepositoryChannel, channelID, releaseID, version string, report progress.Reporter, newSource sourceFactory, executablePath func() (string, error)) (*UpdateResult, *updaterApply.PreparedUpdate, error) {
	id, parseErr := strconv.ParseInt(releaseID, 10, 64)
	target, versionErr := semver.NewVersion(version)
	if channelID == "" || versionErr != nil || parseErr != nil || id == 0 {
		return nil, nil, errors.New("请先检查并确认要下载的更新版本")
	}
	var selected systemAPI.RepositoryChannel
	for _, channel := range channels {
		if channel.ID == channelID {
			selected = channel
			break
		}
	}
	if selected.ID == "" {
		return nil, nil, fmt.Errorf("未知更新渠道 %q", channelID)
	}
	attempts := []systemAPI.RepositoryChannel{selected}
	for _, channel := range channels {
		if channel.ID != selected.ID {
			attempts = append(attempts, channel)
		}
	}

	fallbackSource := func(channel string) (selfupdate.Source, error) {
		source, err := newSource(channel)
		if err != nil {
			return nil, err
		}
		return versionMatchingReleaseSource{Source: source, version: target}, nil
	}
	var failures []error
	for index, channel := range attempts {
		if ctx.Err() != nil {
			failures = append(failures, ctx.Err())
			break
		}
		factory, matchID := newSource, id
		if index > 0 {
			factory, matchID = fallbackSource, 0
		}
		release, source, err := detectRelease(ctx, channel, matchID, factory)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if release == nil || release.Version() != version {
			failures = append(failures, fmt.Errorf("%s 上的版本 %s 已不可用", channel.ID, version))
			continue
		}
		check := buildCheckResult(channel.ID, release)
		if !check.HasUpdate {
			return &UpdateResult{TargetVersion: version, Message: "当前已经是最新版本。", Check: *check}, nil, nil
		}
		path, err := executablePath()
		if err != nil {
			return nil, nil, fmt.Errorf("resolve executable path: %w", err)
		}
		downloadCtx, cancel := context.WithTimeout(ctx, appUpdateDownloadTimeout)
		prepared, err := updaterApply.PrepareRelease(downloadCtx, source, release, path, updaterApply.Config{
			CommandName: appUpdateCommand, ChecksumName: appUpdateChecksum, DownloadProgress: report,
		})
		cancel()
		if err != nil {
			failures = append(failures, fmt.Errorf("%s 准备更新失败: %w", channel.ID, err))
			continue
		}
		return &UpdateResult{
			Prepared: true, TargetVersion: release.Version(),
			Message: "更新包已下载并校验，5 秒后将自动退出安装并重新打开应用。", Check: *check,
		}, prepared, nil
	}
	return nil, nil, fmt.Errorf("无法准备版本 %s 的更新：%w", version, errors.Join(failures...))
}
