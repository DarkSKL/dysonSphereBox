package client

// 文件职责：按发布渠道创建 go-selfupdate 更新源。
// 使用：updater 根包在检查 Release 或应用更新前调用 New。
// 边界：只完成对象构造，不访问远端 Release、不下载资产、不读取当前版本。

import (
	"DysonSphereBox/apiDefinition/system"
	giteeSource "DysonSphereBox/helper/updater/gitee/source"
	"fmt"

	selfupdate "github.com/creativeprojects/go-selfupdate"
)

// NewSource 创建指定渠道的更新源。
// 职责：将渠道标识映射到 go-selfupdate.Source。
// 使用：检查更新和应用更新时创建当前任务的附件源。
// 边界：只完成对象构造，不访问远端 Release，也不下载资产。
func NewSource(channel string) (selfupdate.Source, error) {
	switch channel {
	case system.RepositoryGitee:
		return giteeSource.NewSource(giteeSource.Config{APIBaseURL: system.GiteeAPIBaseURL})
	case system.RepositoryGitHub:
		return selfupdate.NewGitHubSource(selfupdate.GitHubConfig{})
	default:
		return nil, fmt.Errorf("unsupported update source %q", channel)
	}
}
