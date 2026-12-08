package updater

// 文件职责：检查新版本并准备经过校验的更新文件。
// 使用：系统更新服务调用 PrepareAppUpdate，保存返回的安装准备结果。
// 边界：准备期间不替换当前程序；实际替换由服务在应用退出时交接。

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	systemAPI "DysonSphereBox/apiDefinition/system"
	updaterApply "DysonSphereBox/helper/updater/apply"
	updaterClient "DysonSphereBox/helper/updater/client"
	"DysonSphereBox/helper/updater/progress"
	selfupdate "github.com/creativeprojects/go-selfupdate"
)

// ErrUpdateInProgress 职责：标识下载准备仍在执行；使用：服务和关闭钩子识别忙碌状态；边界：不用于助手交接失败。
var ErrUpdateInProgress = errors.New("更新包正在下载或校验，请完成后再退出")

// PrepareAppUpdate 职责：下载并校验用户确认的版本；使用：系统更新服务调用；边界：只从选定的仓库定位该版本及其附件。
// 逻辑流：1. 校验渠道与版本 => 2. 从该渠道定位指定 Release => 3. 下载校验并暂存新版。
func PrepareAppUpdate(ctx context.Context, channelID string, releaseID string, version string, report progress.Reporter) (*UpdateResult, *updaterApply.PreparedUpdate, error) {
	id, parseErr := strconv.ParseInt(releaseID, 10, 64)
	if channelID == "" || version == "" || parseErr != nil || id == 0 {
		return nil, nil, errors.New("请先检查并确认要下载的更新版本")
	}
	channels, err := systemAPI.RepositoryChannels()
	if err != nil {
		return nil, nil, err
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
	release, source, err := detectRelease(ctx, selected, id, updaterClient.NewSource)
	if err != nil {
		return nil, nil, err
	}
	if release == nil || release.Version() != version {
		return nil, nil, fmt.Errorf("%s 上的版本 %s 已不可用，请重新检查更新", channelID, version)
	}
	check := buildCheckResult(channelID, release)
	if !check.HasUpdate {
		return &UpdateResult{TargetVersion: version, Message: "当前已经是最新版本。", Check: *check}, nil, nil
	}
	executablePath, err := selfupdate.ExecutablePath()
	if err != nil {
		return nil, nil, fmt.Errorf("resolve executable path: %w", err)
	}
	downloadCtx, cancel := context.WithTimeout(ctx, appUpdateDownloadTimeout)
	defer cancel()
	prepared, err := updaterApply.PrepareRelease(downloadCtx, source, release, executablePath, updaterApply.Config{
		CommandName: appUpdateCommand, ChecksumName: appUpdateChecksum, DownloadProgress: report,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("prepare app update: %w", err)
	}
	return &UpdateResult{
		Prepared: true, TargetVersion: release.Version(),
		Message: "更新包已下载并校验，5 秒后将自动退出安装并重新打开应用。", Check: *check,
	}, prepared, nil
}
