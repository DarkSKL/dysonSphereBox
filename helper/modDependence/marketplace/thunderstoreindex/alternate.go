package thunderstoreindex

// 文件职责：在现有索引快照中寻找同一组件版本的备用下载地址。
// 使用：主地址失败后调用，适用于框架与普通模组。
// 边界：只读本机目录缓存，不为寻找备用地址额外发起目录请求。

import (
	"context"
	"net/url"
	"strings"

	"DysonSphereBox/helper/modDependence/marketplace/cache"
	"DysonSphereBox/helper/modDependence/marketplace/publichttp"
	"DysonSphereBox/helper/modDependence/marketplace/thunderstoreview"
)

// CachedAlternateURL 职责：查找同包同版本的另一个地址。使用：下载失败后的有限重试。边界：保持既有传输边界，不擅自切换版本。
func CachedAlternateURL(ctx context.Context, key, primary string) string {
	initial, err := url.Parse(strings.TrimSpace(primary))
	if err != nil || !publichttp.AllowedURL(initial, true) {
		return ""
	}
	packages, ok := cache.ReadThunderstorePackagesWithContext(ctx, true)
	if !ok {
		return ""
	}
	_, version, ok := thunderstoreview.NewIndex(packages).Exact(key)
	if !ok || ctx.Err() != nil {
		return ""
	}
	next, err := url.Parse(strings.TrimSpace(version.DownloadURL))
	if err != nil || !publichttp.CanFollow(initial, next) || next.String() == initial.String() {
		return ""
	}
	return next.String()
}
