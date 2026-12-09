package core

// 文件职责：提供项目内直接访问外部 HTTPS 资源时复用的标准 HTTP 客户端构造。
// 使用：helper 或第三方适配器需要直接请求 Thunderstore、Gitee 或下载资源时调用。
// 边界：只配置标准库 http.Client 的通用传输行为，不解析业务响应、不记录业务日志。

import (
	"DysonSphereBox/core/diagnostics"
	"crypto/tls"
	"net/http"
	"time"
)

// NewHTTPStandardClient 创建允许跳过证书校验的标准 HTTP 客户端。
// 职责：统一规避用户网络代理、加速器或拦截软件导致的 x509 unknown authority 错误。
// 使用：盒子服务器与外部资源访问共用标准传输配置。
// 边界：跳过证书校验会降低 HTTPS 身份验证强度；调用方仍需负责 HTTP 状态码、文件完整性和业务响应校验。
func NewHTTPStandardClient(timeout time.Duration) *http.Client {
	return NewHTTPDownloadClient(timeout, 0)
}

// NewHTTPDownloadClient 职责：为大文件下载配置总时限和响应头时限；使用：外部资源下载适配器调用。
// 边界：沿用标准客户端的 TLS 兼容和诊断配置；非正响应头时限保留默认传输配置。
func NewHTTPDownloadClient(timeout time.Duration, responseHeaderTimeout time.Duration) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	transport.ForceAttemptHTTP2 = true
	transport.MaxIdleConns = 64
	transport.MaxIdleConnsPerHost = 24
	if responseHeaderTimeout > 0 {
		transport.ResponseHeaderTimeout = responseHeaderTimeout
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: diagnostics.Transport{Base: transport},
	}
}
