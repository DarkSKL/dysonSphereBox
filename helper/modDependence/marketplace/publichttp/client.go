package publichttp

// 文件职责：集中市场目录和可执行资源的公开 HTTP 传输校验。
// 使用：Thunderstore 目录、普通模组及 BepInEx 下载。
// 边界：使用系统证书、有限跳转和有界正文，不引入私站客户端或鉴权配置。

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// transport 职责：复用公开请求的连接。使用：同一进程中的目录和资源下载。边界：独立于私站兼容客户端，始终校验 TLS。
var transport = &http.Transport{
	Proxy:             http.ProxyFromEnvironment,
	DialContext:       (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	TLSClientConfig:   &tls.Config{MinVersion: tls.VersionTLS12},
	ForceAttemptHTTP2: true, TLSHandshakeTimeout: 10 * time.Second,
	ResponseHeaderTimeout: 20 * time.Second, IdleConnTimeout: 90 * time.Second,
	MaxIdleConns: 100,
}

// ErrCertificate 职责：标记 TLS 证书校验错误。使用：由调用方给出来源专属提示。边界：不携带 URL 或响应内容。
var ErrCertificate = errors.New("TLS certificate（服务器证书）验证失败")

// AllowedURL 职责：检查公开 HTTP 地址的基本约束。使用：初始地址、跳转及公开 DTO。边界：仅允许 HTTPS 和明确启用的回环 HTTP。
func AllowedURL(address *url.URL, allowLoopback bool) bool {
	return address != nil && address.Hostname() != "" && address.User == nil && address.Opaque == "" &&
		(address.Scheme == "https" || (address.Scheme == "http" && allowLoopback && loopback(address)))
}

// 职责：识别测试回环主机。使用：传输与跳转。边界：不解析非回环域名。
func loopback(address *url.URL) bool {
	host := address.Hostname()
	return strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()
}

// CanFollow 职责：核对公开资源请求前后的传输边界。使用：重定向及同版备用地址。边界：禁止降级，回环请求始终留在同一回环地址。
func CanFollow(initial, next *url.URL) bool {
	return AllowedURL(initial, true) && AllowedURL(next, initial.Scheme == "http") &&
		(!loopback(initial) || strings.EqualFold(initial.Host, next.Host))
}

// CheckRedirect 职责：限制公开重定向并清除来源和鉴权头。使用：每次跟随重定向前。边界：禁止 HTTPS 降级，初始回环请求始终留在同一回环地址。
func CheckRedirect(next *http.Request, prior []*http.Request) error {
	initial := prior[0].URL
	if len(prior) >= 10 || !CanFollow(initial, next.URL) {
		return fmt.Errorf("公开下载重定向不符合传输要求")
	}
	for _, name := range []string{"Referer", "Authorization", "Proxy-Authorization", "Cookie"} {
		next.Header.Del(name)
	}
	return nil
}

// Get 职责：发送有界的公开 GET。使用：accept 为 JSON 时允许标准 gzip，空串表示按原始 ZIP 字节传输。
// 边界：生产主机可由调用方额外限制；网络错误不含 URL 或签名票据。调用方应关闭成功响应。
func Get(ctx context.Context, raw string, timeout time.Duration, accept string, allowHost func(string) bool) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(raw), nil)
	if err != nil || !AllowedURL(request.URL, true) || (!loopback(request.URL) && allowHost != nil && !allowHost(request.URL.Hostname())) {
		return nil, fmt.Errorf("公开下载地址不符合传输要求")
	}
	if accept == "" {
		request.Header.Set("Accept-Encoding", "identity")
	} else {
		request.Header.Set("Accept", accept)
	}
	client := &http.Client{Timeout: timeout, Transport: transport, CheckRedirect: func(next *http.Request, prior []*http.Request) error {
		if err := CheckRedirect(next, prior); err != nil {
			return err
		}
		if allowHost != nil && !loopback(request.URL) && !allowHost(next.URL.Hostname()) {
			return fmt.Errorf("公开下载重定向到了不受支持的主机")
		}
		return nil
	}}
	response, err := client.Do(request)
	if err == nil {
		return response, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var certificate *tls.CertificateVerificationError
	if errors.As(err, &certificate) {
		return nil, ErrCertificate
	}
	var timeoutError net.Error
	if errors.As(err, &timeoutError) && timeoutError.Timeout() {
		return nil, fmt.Errorf("公开下载请求超时：%w", context.DeadlineExceeded)
	}
	return nil, fmt.Errorf("公开下载网络请求失败或重定向不符合传输要求")
}

// CheckResponse 职责：确认响应是完整正文且声明大小合法。使用：创建暂存文件或分配正文之前。边界：实际流长度仍由 CopyBody 核验。
func CheckResponse(response *http.Response, limit int64, identity bool) error {
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Range") != "" {
		return fmt.Errorf("服务器返回非完整 HTTP 响应：%d", response.StatusCode)
	}
	if response.ContentLength == 0 || response.ContentLength > limit {
		return fmt.Errorf("响应大小无效或超过 %d 字节", limit)
	}
	if identity && response.Header.Get("Content-Encoding") != "" && !strings.EqualFold(response.Header.Get("Content-Encoding"), "identity") {
		return fmt.Errorf("归档响应使用了意外的内容编码")
	}
	return nil
}

// CopyBody 职责：复制并核对 HTTP 正文长度。使用：已通过响应预检的目录与 ZIP。边界：保留本地写入和取消错误，调用方负责清理半成品。
func CopyBody(out io.Writer, in io.Reader, length, limit int64) (int64, error) {
	n, err := io.Copy(out, io.LimitReader(in, limit+1))
	if err != nil {
		return n, err
	}
	if n == 0 || n > limit || (length >= 0 && n != length) {
		return n, fmt.Errorf("下载正文不完整或超过 %d 字节", limit)
	}
	return n, nil
}

// ThunderstoreHost 职责：识别被允许承载公开目录的主机。使用：市场和框架元数据请求。边界：ZIP 的 CDN 跳转单独按照公开传输规则处理。
func ThunderstoreHost(host string) bool {
	host = strings.ToLower(host)
	return host == "thunderstore.io" || strings.HasSuffix(host, ".thunderstore.io")
}
