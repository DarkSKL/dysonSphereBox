package p2p

// 文件职责：集中处理联机地址分类、中文标签和页面地址投影。
// 使用：拨号报告、观测结果、链路失败分类和前端状态共用。
// 边界：只解析已有地址，不解析域名、不访问网络或改变拨号选择。

import (
	"net"
	"strconv"
	"strings"

	ma "github.com/multiformats/go-multiaddr"
	manet "github.com/multiformats/go-multiaddr/net"
)

// 地址归类取值。
// 职责：标注地址能否从外网访问；使用：trace/日志文本与前端投影 kind；边界：只按 IP 判断，不探测可达性。
const (
	// AddrPrivate 职责：私网（RFC 1918、ULA、链路本地）；使用：外网不可达。
	AddrPrivate = "private"
	// AddrPublic 职责：公网；使用：外网可能可达。
	AddrPublic = "public"
	// AddrLoopback 职责：回环；使用：只在本机可达。
	AddrLoopback = "loopback"
	// AddrCGNAT 职责：运营商级 NAT 共享地址 100.64.0.0/10；使用：外网不可达。
	AddrCGNAT = "cgnat"
	// AddrUnknown 职责：无法解析出 IP（例如 DNS 地址）；使用：原样展示。
	AddrUnknown = "unknown"
	// AddrRelay 职责：指定中继地址；使用：诊断；边界：不以服务器 IP 误判房主公网。
	AddrRelay = "relay"
)

// 职责：统一维护运营商共享网段；使用：地址展示与失败分类；边界：不据此判断连通能力。
var cgnatRange = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// IsCGNAT 职责：判断一个 IP 是否属于运营商共享网段；使用：候选展示与链路失败归因；边界：仅检查网段，不访问网络。
func IsCGNAT(ip net.IP) bool {
	return cgnatRange.Contains(ip)
}

// ClassifyAddr 职责：归类原始地址；使用：观测诊断；边界：无法解析时返回未知类别。
func ClassifyAddr(raw string) string {
	addr, err := ma.NewMultiaddr(strings.TrimSpace(raw))
	if err != nil {
		return AddrUnknown
	}
	return classify(addr)
}

// 职责：按传输类型和 IP 归类；使用：地址展示与汇总；边界：中继优先，无法解析 IP 时返回未知。
func classify(addr ma.Multiaddr) string {
	if IsCircuit(addr) {
		return AddrRelay
	}
	ip, err := manet.ToIP(addr)
	if err != nil {
		return AddrUnknown
	}
	switch {
	case ip.IsLoopback():
		return AddrLoopback
	case IsCGNAT(ip):
		return AddrCGNAT
	case ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified():
		return AddrPrivate
	default:
		return AddrPublic
	}
}

// KindText 职责：展示地址类别的中文说明；使用：诊断文字；边界：未识别的类别统一显示未知。
func KindText(kind string) string {
	switch kind {
	case AddrRelay:
		return "中继"
	case AddrPrivate:
		return "私网"
	case AddrPublic:
		return "公网"
	case AddrLoopback:
		return "回环"
	case AddrCGNAT:
		return "CGNAT"
	default:
		return "未知"
	}
}

// 职责：生成地址的紧凑写法；使用：诊断文本与投影；边界：中继或无法解析 IP 与端口时保留原文。
func shortAddr(addr ma.Multiaddr) string {
	if IsCircuit(addr) {
		return addr.String()
	}
	ip, err := manet.ToIP(addr)
	if err != nil {
		return addr.String()
	}
	transport, port := "", ""
	if value, err := addr.ValueForProtocol(ma.P_TCP); err == nil {
		transport, port = "tcp", value
	} else if value, err := addr.ValueForProtocol(ma.P_UDP); err == nil {
		transport, port = "udp", value
		if _, err := addr.ValueForProtocol(ma.P_QUIC_V1); err == nil {
			transport = "quic"
		}
	}
	if port == "" {
		return addr.String()
	}
	return transport + " " + net.JoinHostPort(ip.String(), port)
}

// 职责：合并紧凑地址与类别；使用：拨号说明；边界：只消费解析后的地址。
func describe(addr ma.Multiaddr) string {
	return shortAddr(addr) + " " + KindText(classify(addr))
}

// DescribeAddr 职责：生成带类别的紧凑地址；使用：诊断文字；边界：无法解析时保留原文并标注未知。
func DescribeAddr(raw string) string {
	addr, err := ma.NewMultiaddr(strings.TrimSpace(raw))
	if err != nil {
		return raw + " " + KindText(AddrUnknown)
	}
	return describe(addr)
}

// DescribeAddrs 职责：对一组原始地址生成诊断文本；使用：成员无法解析房主信息时；边界：保留原顺序与非法地址说明。
func DescribeAddrs(addrs []string) []string {
	result := make([]string, 0, len(addrs))
	for _, raw := range addrs {
		result = append(result, DescribeAddr(raw))
	}
	return result
}

// ClassifiedAddr 是一条带归类的地址。
// 职责：前端网络诊断展示；使用：multiplayer:state network；边界：Addr 为原始 multiaddr。
type ClassifiedAddr struct {
	// Addr 职责：原始 multiaddr；使用：复制与排障；边界：只读。
	Addr string `json:"addr"`
	// Display 职责：紧凑写法（传输 IP:端口）；使用：展示；边界：无法解析时同 Addr。
	Display string `json:"display"`
	// Kind 职责：归类 private/public/loopback/cgnat/unknown；使用：前端标注与提示；边界：只按 IP 判断。
	Kind string `json:"kind"`
}

// ClassifyAddrs 职责：生成地址列表的展示投影；使用：网络诊断；边界：保留原值和顺序，空输入返回空数组。
func ClassifyAddrs(addrs []string) []ClassifiedAddr {
	result := make([]ClassifiedAddr, 0, len(addrs))
	for _, raw := range addrs {
		item := ClassifiedAddr{Addr: raw, Display: raw, Kind: AddrUnknown}
		if addr, err := ma.NewMultiaddr(strings.TrimSpace(raw)); err == nil {
			item.Display, item.Kind = shortAddr(addr), classify(addr)
		}
		result = append(result, item)
	}
	return result
}

// HasPublic 职责：检查是否存在公网候选；使用：房主网络提示；边界：中继入口不等于房主公网地址。
func HasPublic(addrs []ClassifiedAddr) bool {
	for _, item := range addrs {
		if item.Kind == AddrPublic {
			return true
		}
	}
	return false
}

// KindSummary 职责：按原有顺序汇总地址类别；使用：拨号追踪详情；边界：只列非零项，保留既有类别范围。
func KindSummary(addrs []ma.Multiaddr) string {
	counts := map[string]int{}
	for _, addr := range addrs {
		counts[classify(addr)]++
	}
	parts := []string{}
	for _, kind := range []string{AddrPublic, AddrPrivate, AddrCGNAT, AddrLoopback, AddrUnknown} {
		if counts[kind] > 0 {
			parts = append(parts, KindText(kind)+"="+strconv.Itoa(counts[kind]))
		}
	}
	return strings.Join(parts, " ")
}
