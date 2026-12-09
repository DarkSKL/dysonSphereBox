package source

// 文件职责：构造 GitHub 更新源，读取发布并缓存附件。
// 使用：应用更新检查及下载前的版本确认。
// 边界：每次检查创建单独实例；文件读取和完整性校验由下载及应用流程负责。

import (
	systemAPI "DysonSphereBox/apiDefinition/system"
	"DysonSphereBox/core"
	"DysonSphereBox/core/diagnostics"
	"DysonSphereBox/utils"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"net/http"
	"net/url"
	"strings"
	"time"

	selfupdate "github.com/creativeprojects/go-selfupdate"
)

// 职责：定义请求默认值；使用：GitHub 更新源；边界：自定义客户端控制其传输配置。
const (
	// defaultHTTPTimeout 职责：限制元数据请求；使用：默认列表客户端；边界：不限制大文件下载。
	defaultHTTPTimeout = 30 * time.Second
	// defaultDownloadTimeout 职责：限制附件请求全程；使用：下载客户端；边界：保留调用上下文的更短时限。
	defaultDownloadTimeout = 60 * time.Minute
	// defaultDownloadHeaderTimeout 职责：限制响应头等待；使用：默认下载传输；边界：不控制响应体传输。
	defaultDownloadHeaderTimeout = 60 * time.Second
	// updaterUserAgent 职责：标识应用更新器；使用：GitHub 请求；边界：不含版本或凭据。
	updaterUserAgent = "DysonSphereBox-Updater"
)

// Config 职责：配置 GitHub 更新源；使用：工厂或本地测试；边界：不绑定具体仓库。
type Config struct {
	// APIBaseURL 职责：指定 API 根地址；使用：构造列表请求；边界：为空时使用 api.github.com。
	APIBaseURL string
	// Token 职责：提供可选的 GitHub 凭据；使用：API 请求 Bearer 头；边界：公开附件可匿名下载。
	Token string
	// HTTPClient 职责：注入代理或测试传输；使用：列表请求及下载客户端克隆；边界：不修改原客户端。
	HTTPClient *http.Client
}

// Source 职责：实现 GitHub Release 和附件访问；使用：每次更新操作创建独立实例；边界：先列出发布再下载资产。
type Source struct {
	// apiBaseURL 职责：保存规范化的 API 地址；使用：列表请求和认证域检查；边界：不包含查询参数。
	apiBaseURL *url.URL
	// token 职责：保存访问凭据；使用：添加到同源 API 请求；边界：不向错误输出或直链请求传递。
	token string
	// httpClient 职责：请求发布元数据；使用：列表读取；边界：不承担附件长时间传输。
	httpClient *http.Client
	// downloadClient 职责：传输附件；使用：下载更新包及校验文件；边界：独立于列表时限。
	downloadClient *http.Client
	// assets 职责：按 ID 缓存附件数据；使用：下载定位；边界：仅保留最近一次成功查询。
	assets map[int64]githubAsset
}

// NewSource 职责：校验 API 地址并初始化更新源；使用：更新客户端工厂；边界：创建时不执行网络请求。
func NewSource(config Config) (*Source, error) {
	base := strings.TrimRight(strings.TrimSpace(config.APIBaseURL), "/")
	if base == "" {
		base = systemAPI.GitHubAPIBaseURL
	}
	apiBaseURL, err := url.Parse(base)
	if err != nil || apiBaseURL.Host == "" || (apiBaseURL.Scheme != "https" && apiBaseURL.Scheme != "http") ||
		apiBaseURL.User != nil || apiBaseURL.RawQuery != "" || apiBaseURL.Fragment != "" {
		return nil, errors.New("invalid github API base URL")
	}
	httpClient := config.HTTPClient
	var downloadClient *http.Client
	if httpClient == nil {
		httpClient = core.NewHTTPStandardClient(defaultHTTPTimeout)
		downloadClient = core.NewHTTPDownloadClient(defaultDownloadTimeout, defaultDownloadHeaderTimeout)
	} else {
		cloned := *httpClient
		cloned.Timeout = defaultDownloadTimeout
		downloadClient = &cloned
	}
	return &Source{
		apiBaseURL: apiBaseURL, token: strings.TrimSpace(config.Token),
		httpClient: httpClient, downloadClient: downloadClient,
	}, nil
}

// ListReleases 职责：读取发布及其附件；使用：go-selfupdate 检测可用版本；边界：非 2xx 只返回状态码。
// 逻辑流：1. 构造列表请求 => 2. 解码元数据 => 3. 补齐 ID 并更新附件缓存。
func (source *Source) ListReleases(ctx context.Context, repository selfupdate.Repository) ([]selfupdate.SourceRelease, error) {
	owner, repo, err := repository.GetSlug()
	if err != nil {
		return nil, err
	}
	path, err := utils.ResolveAPIPath(systemAPI.RepositoryReleasesPath, systemAPI.RepositoryReleasePathParams{Owner: owner, Repo: repo})
	if err != nil {
		return nil, err
	}
	endpoint := source.apiBaseURL.String() + path + "?per_page=100"
	response, err := source.get(ctx, source.httpClient, endpoint, "application/vnd.github+json", true)
	if err != nil {
		return nil, fmt.Errorf("list github releases: %w", err)
	}
	defer response.Body.Close()

	var releases []githubRelease
	if err := json.NewDecoder(response.Body).Decode(&releases); err != nil {
		return nil, errors.New("invalid github releases response")
	}
	assets := make(map[int64]githubAsset)
	result := make([]selfupdate.SourceRelease, 0, len(releases))
	for i := range releases {
		release := &releases[i]
		if release.ID == 0 {
			release.ID = stableID(release.TagName)
		}
		for j := range release.Assets {
			asset := (*githubAsset)(&release.Assets[j])
			if asset.ID == 0 {
				asset.ID = stableID(fmt.Sprintf("%d:%s", release.ID, asset.Name))
			}
			assets[asset.ID] = *asset
		}
		result = append(result, release)
	}
	source.assets = assets
	return result, nil
}

// 职责：发送 GitHub 请求并限制错误输出；使用：元数据与附件读取；边界：仅给同源 API 请求附加凭据。
// 逻辑流：1. 创建请求并设置头 => 2. 发送请求 => 3. 过滤状态及敏感错误内容。
func (source *Source) get(ctx context.Context, client *http.Client, endpoint string, accept string, api bool) (*http.Response, error) {
	request, err := http.NewRequestWithContext(diagnostics.WithoutTransportErrorDetails(ctx), http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("invalid github request URL")
	}
	request.Header.Set("Accept", accept)
	request.Header.Set("User-Agent", updaterUserAgent)
	if api && source.token != "" {
		if !strings.EqualFold(request.URL.Host, source.apiBaseURL.Host) || request.URL.Scheme != source.apiBaseURL.Scheme {
			return nil, errors.New("github asset API URL differs from the configured API origin")
		}
		request.Header.Set("Authorization", "Bearer "+source.token)
	}
	response, err := client.Do(request)
	if err != nil {
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case errors.Is(err, context.DeadlineExceeded):
			return nil, context.DeadlineExceeded
		default:
			return nil, errors.New("github HTTP request failed")
		}
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		_ = response.Body.Close()
		return nil, fmt.Errorf("github HTTP status %d", response.StatusCode)
	}
	return response, nil
}

// 职责：为远端缺失的 ID 生成稳定替代值；使用：发布和附件缓存；边界：不用于持久化且可能发生哈希碰撞。
func stableID(value string) int64 {
	hash := fnv.New64a()
	_, _ = hash.Write([]byte(value))
	return int64(hash.Sum64() & 0x7fffffffffffffff)
}
