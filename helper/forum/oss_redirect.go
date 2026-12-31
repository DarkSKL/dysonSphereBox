package forum

// 文件职责：执行鉴权资源从 Slim 跳转到 OSS 的单跳直连。
// 使用：托管媒体代理和托管文件下载。边界：仅访问公网 HTTPS，认证信息和签名地址不进入错误或诊断日志。

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	api "DysonSphereBox/apiDefinition"
	"DysonSphereBox/core/request"
)

// errInvalidOSSLocation 职责：报告不允许的 Location；使用：媒体和文件错误映射；边界：不包含签名 URL。
var errInvalidOSSLocation = errors.New("OSS 跳转地址无效")

// IsInvalidOSSLocation 职责：识别被拒绝的 OSS 跳转；使用：市场错误提示；边界：不向外暴露目标地址或传输错误。
func IsInvalidOSSLocation(err error) bool {
	return errors.Is(err, errInvalidOSSLocation)
}

// tunFakeIPv4 职责：标识 TUN 合成地址；使用：仅允许通过检查的 HTTPS 域名拨号；边界：仍然拒绝直接使用此段的 IP 字面量。
var tunFakeIPv4 = netip.MustParsePrefix("198.18.0.0/15")

// ossDomainName 职责：核对完整 DNS 主机名；使用：限定合成地址例外；边界：仅匹配规范化的 ASCII 域名，拒绝单标签和数字顶级域。
var ossDomainName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`)

// domainFakeIPKey 职责：标记本次域名请求；使用：从跳转检查传递到实际拨号；边界：不写入请求头或共享客户端。
type domainFakeIPKey struct{}

// allowsDomainFakeIP 职责：读取单次请求标记；使用：拨号前复核；边界：默认不允许合成地址。
func allowsDomainFakeIP(ctx context.Context) bool {
	return ctx.Value(domainFakeIPKey{}) == true
}

// globalOSSIPv6 职责：限定公网 IPv6 的全局单播前缀；使用：实际拨号和字面量校验；边界：仍需检查特殊用途地址。
var globalOSSIPv6 = netip.MustParsePrefix("2000::/3")

// specialOSSNetworks 职责：补充头像 IP 校验未覆盖的非公网与过渡地址；使用：检查字面量和拨号 IP；边界：仅作用于 OSS 直连。
var specialOSSNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	tunFakeIPv4,
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

// isPublicOSSIP 职责：判断 OSS 可连接的公网 IP；使用：校验 URL 与实际连接目标；边界：拒绝特殊用途和带作用域的地址。
func isPublicOSSIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if ip.Zone() != "" || !ip.IsGlobalUnicast() || !isPublicAvatarIP(ip.AsSlice()) {
		return false
	}
	if ip.Is6() && !globalOSSIPv6.Contains(ip) {
		return false
	}
	for _, network := range specialOSSNetworks {
		if network.Contains(ip) {
			return false
		}
	}
	return true
}

// checkOSSDialAddress 职责：核对 DNS 解析后的实际目标；使用：每次建立连接前执行；边界：域名例外只覆盖 TUN 合成网段，不放宽其他特殊地址。
func checkOSSDialAddress(ctx context.Context, _, address string, _ syscall.RawConn) error {
	target, err := netip.ParseAddrPort(address)
	if err != nil || target.Addr().Zone() != "" {
		return errInvalidOSSLocation
	}
	addr := target.Addr()
	if isPublicOSSIP(addr) || (allowsDomainFakeIP(ctx) && tunFakeIPv4.Contains(addr.Unmap())) {
		return nil
	}
	return errInvalidOSSLocation
}

// sharedOSSHTTPClient 职责：复用直连请求的标准连接池；使用：媒体和文件流；边界：校验 TLS、不走代理、没有 Cookie Jar，禁止继续重定向。
var sharedOSSHTTPClient = sync.OnceValue(func() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	// HTTPS 也必须经受控拨号，随后由标准库使用系统根证书核验原始主机名。
	transport.DialTLS = nil
	transport.DialTLSContext = nil
	transport.TLSClientConfig = nil
	dialer := net.Dialer{
		Timeout:        30 * time.Second,
		KeepAlive:      30 * time.Second,
		ControlContext: checkOSSDialAddress,
	}
	transport.DialContext = dialer.DialContext
	return &http.Client{
		Transport:     transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
})

// streamForumResource 职责：交付 Slim 流或 OSS 流及 Slim 302 头部；使用：媒体代理和托管下载；边界：认证处理只读取 Slim 响应。
func streamForumResource(ctx context.Context, adapter *request.Adapter, desc *api.ApiDesc, input request.Input, consume func(*http.Response, http.Header) error) error {
	return request.Stream(ctx, adapter, desc, input, func(ctx context.Context, resp *http.Response) error {
		if resp.StatusCode != http.StatusFound {
			return consume(resp, nil)
		}
		direct, err := openOSSRedirect(ctx, desc, input, resp.Header.Get("Location"))
		if err != nil {
			return err
		}
		defer direct.Body.Close()
		return consume(direct, resp.Header)
	})
}

// openOSSRedirect 职责：在原请求上下文中执行一次无凭据的 OSS 请求；使用：Slim 302 的媒体与下载回调；边界：仅透传媒体范围头，调用者关闭成功响应体。
// 逻辑流：1. 校验签名目标 => 2. 仅向目标发起新请求 => 3. 验收流式状态并交给原消费端。
func openOSSRedirect(ctx context.Context, desc *api.ApiDesc, input request.Input, location string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, desc.Method, location, nil)
	if err != nil || req.URL.Scheme != "https" || req.URL.Opaque != "" || req.URL.User != nil {
		return nil, errInvalidOSSLocation
	}
	host := strings.ToLower(strings.TrimSuffix(req.URL.Hostname(), "."))
	if host == "" || isLocalForumHost(host) {
		return nil, errInvalidOSSLocation
	}
	bracketed := strings.HasPrefix(req.URL.Host, "[")
	ip, ipErr := netip.ParseAddr(host)
	if ipErr == nil {
		if bracketed != ip.Is6() || !isPublicOSSIP(ip) {
			return nil, errInvalidOSSLocation
		}
	} else if bracketed || strings.Contains(host, ":") {
		return nil, errInvalidOSSLocation
	}
	if port := req.URL.Port(); port != "" {
		if number, err := strconv.ParseUint(port, 10, 16); err != nil || number == 0 {
			return nil, errInvalidOSSLocation
		}
	}
	// 保留 URL 域名用于 TLS 验证。仅向此请求的拨号上下文授权，IP 字面量始终执行公网检查。
	if ipErr != nil && len(host) <= 253 && ossDomainName.MatchString(host) {
		req = req.WithContext(context.WithValue(ctx, domainFakeIPKey{}, true))
	}
	media := desc.Response == api.RangeResponse
	if media && input.Range != "" {
		req.Header.Set("Range", input.Range)
	}
	if media && input.IfRange != "" {
		req.Header.Set("If-Range", input.IfRange)
	}
	resp, err := sharedOSSHTTPClient().Do(req)
	if err != nil {
		if interrupted := ctx.Err(); interrupted != nil {
			return nil, interrupted
		}
		if errors.Is(err, errInvalidOSSLocation) {
			return nil, errInvalidOSSLocation
		}
		return nil, &request.Error{Kind: request.TransportFailed}
	}
	if resp.StatusCode == http.StatusOK || (media && (resp.StatusCode == http.StatusPartialContent || resp.StatusCode == http.StatusRequestedRangeNotSatisfiable)) {
		return resp, nil
	}
	_ = resp.Body.Close()
	return nil, &request.Error{Kind: request.TransportFailed, Status: resp.StatusCode}
}
