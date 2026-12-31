package thunderstoreindex

// 文件职责：通过公开 HTTPS 端点或现有 SQLite 缓存读取原始市场目录。
// 使用：市场列表、更新和安装按操作读取一次。
// 边界：仅完整非空的目录写入缓存，主动取消时直接结束。

import (
	"bytes"
	"context"
	"fmt"
	"sync"
	"time"

	ts "DysonSphereBox/apiDefinition/modDependence/thunderstore"
	"DysonSphereBox/helper/modDependence/marketplace/cache"
	"DysonSphereBox/helper/modDependence/marketplace/publichttp"
	"DysonSphereBox/helper/modDependence/marketplace/thunderstoreview"
)

// refreshWrites 职责：按请求启动顺序提交目录。使用：缓存失效或强刷后的并发回源。边界：网络读取并行，较早请求的迟到结果不能覆盖较新请求的目录。
var refreshWrites struct {
	mu     sync.Mutex
	issued uint64
	latest uint64
}

// LoadIndex 职责：为当前操作加载并建立可复用索引。使用：市场列表、依赖解析和更新。边界：索引仅引用本次读取的快照。
func LoadIndex(ctx context.Context, useCache bool) (*thunderstoreview.Index, error) {
	packages, err := LoadPackages(ctx, useCache)
	if err != nil {
		return nil, err
	}
	idx := thunderstoreview.NewIndex(packages)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return idx, nil
}

// LoadPackages 职责：返回完整 Thunderstore 原始目录。使用：市场查询和依赖解析。边界：强制刷新返回远端错误，普通读取可回退离线快照。
func LoadPackages(ctx context.Context, useCache bool) ([]ts.Package, error) {
	return loadPackages(ctx, useCache, ts.IndexURL)
}

// 职责：执行缓存与网络的时序策略。使用：生产公开 URL 和本机模拟测试。边界：过期快照只在网络失败后读取，取消不回退或写入。
func loadPackages(ctx context.Context, useCache bool, endpoint string) ([]ts.Package, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if useCache {
		if packages, ok := cache.ReadThunderstorePackagesWithContext(ctx, false); ok {
			return packages, nil
		}
	}
	order, fetched := startRefresh()
	packages, content, err := fetchCatalog(ctx, endpoint)
	if cancelled := ctx.Err(); cancelled != nil {
		return nil, cancelled
	}
	if err == nil {
		writeRefresh(ctx, content, fetched, order)
		if cancelled := ctx.Err(); cancelled != nil {
			return nil, cancelled
		}
		return packages, nil
	}
	if useCache {
		if cached, ok := cache.ReadThunderstorePackagesWithContext(ctx, true); ok {
			return cached, nil
		}
	}
	if cancelled := ctx.Err(); cancelled != nil {
		return nil, cancelled
	}
	return nil, err
}

// 职责：为远端刷新保留启动次序和时间。使用：实际发出请求前。边界：分配完即释放锁，网络访问不持锁。
func startRefresh() (uint64, time.Time) {
	refreshWrites.mu.Lock()
	defer refreshWrites.mu.Unlock()
	refreshWrites.issued++
	return refreshWrites.issued, time.Now()
}

// 职责：用进程内顺序消除并发刷新时钟同刻或倒退造成的覆盖。使用：通过完整目录校验后。边界：只序列化缓存写入，取消不更新顺序。
func writeRefresh(ctx context.Context, content []byte, fetched time.Time, order uint64) {
	refreshWrites.mu.Lock()
	defer refreshWrites.mu.Unlock()
	if ctx.Err() != nil || order < refreshWrites.latest {
		return
	}
	cache.WriteThunderstoreCatalog(ctx, content, fetched)
	if ctx.Err() == nil {
		refreshWrites.latest = order
	}
}

// 职责：以标准 TLS 验证下载完整目录。使用：缓存不满足或强刷。边界：只接受可信 HTTPS 或回环测试，限制响应且避免泄露请求 URL。
func fetchCatalog(ctx context.Context, endpoint string) ([]ts.Package, []byte, error) {
	response, err := publichttp.Get(ctx, endpoint, 60*time.Second, "application/json", publichttp.ThunderstoreHost)
	if err != nil {
		return nil, nil, fmt.Errorf("读取 Thunderstore 目录：%w", err)
	}
	defer response.Body.Close()
	const limit = thunderstoreview.MaxCatalogBytes
	if err := publichttp.CheckResponse(response, limit, false); err != nil {
		return nil, nil, fmt.Errorf("读取 Thunderstore 目录：%w", err)
	}
	var body bytes.Buffer
	if _, err := publichttp.CopyBody(&body, response.Body, response.ContentLength, limit); err != nil {
		return nil, nil, fmt.Errorf("读取 Thunderstore 目录正文：%w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	content := body.Bytes()
	packages, err := thunderstoreview.DecodeCatalog(content)
	return packages, content, err
}
