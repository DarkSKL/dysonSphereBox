package remote

// 文件职责：为 BepInEx 元数据和 ZIP 请求映射框架专属错误。
// 使用：框架解析与下载；边界：复用独立公开传输，错误不含签名 URL。

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/marketplace/publichttp"
)

// get 职责：发出可取消的框架 ZIP 请求。使用：下载缓存未命中时。边界：使用严格 TLS 和受限的公开重定向。
func get(ctx context.Context, rawURL string, timeout time.Duration) (*http.Response, error) {
	response, err := publichttp.Get(ctx, rawURL, timeout, "", nil)
	return response, frameworkRequestError(ctx, err)
}

// 职责：将公开请求失败转换为框架阶段错误。使用：目录及 ZIP 请求。边界：保留取消语义及安全的底层错误。
func frameworkRequestError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return fileops.ErrInstallCancelled
	}
	if errors.Is(err, publichttp.ErrCertificate) {
		return fmt.Errorf("BepInEx 服务器 TLS 证书验证失败：%w", err)
	}
	return err
}

// publicDownloadURL 职责：校验可返回给 Wails 的公开下载入口；使用：解析索引元数据；边界：签名参数只允许出现在实际请求过程中，不返回给界面。
func publicDownloadURL(raw string) (string, error) {
	address, err := url.Parse(raw)
	if err != nil || !publichttp.AllowedURL(address, false) || address.RawQuery != "" || address.ForceQuery || address.Fragment != "" {
		return "", errors.New("Thunderstore 未提供公开的 BepInEx 下载地址")
	}
	return address.String(), nil
}
