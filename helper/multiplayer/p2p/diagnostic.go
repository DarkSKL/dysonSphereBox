package p2p

// 文件职责：生成地址观测、拨号和原生 DCUtR 的诊断记录；使用：service trace；边界：只复制真实输入，不推断未尝试传输的失败。

import (
	"time"

	mpAPI "DysonSphereBox/apiDefinition/multiplayer"
	mpConstant "DysonSphereBox/constant/multiplayer"

	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/protocol/holepunch"
	ma "github.com/multiformats/go-multiaddr"
)

// AddrStrings 职责：复制 multiaddr 为诊断字符串；使用：监听和候选快照；边界：不探测可达性。
func AddrStrings(addrs []ma.Multiaddr) []string {
	out := make([]string, 0, len(addrs))
	for _, addr := range addrs {
		out = append(out, addr.String())
	}
	return out
}

// HolePunchTrace 职责：投影原生 DCUtR 时间、实际远端候选及进度；使用：控制器补房间身份后上报；边界：HostAddrs 只是库宣告，Start/Attempt 不算失败。
func HolePunchTrace(h *Host, evt *holepunch.Event) mpAPI.LinkTraceRequest {
	d := &mpAPI.TraceDiagnostic{Event: evt.Type, LocalPeerID: evt.Peer.String(), RemotePeerID: evt.Remote.String(),
		AtMs: evt.Timestamp / int64(time.Millisecond), ListenAddrs: AddrStrings(h.Network().ListenAddresses()), HostAddrs: AddrStrings(h.Addrs())}
	trace := mpAPI.LinkTraceRequest{Stage: mpConstant.TraceDCUtR, Detail: evt.Type, Result: "progress", Diagnostic: d}
	switch detail := evt.Evt.(type) {
	case *holepunch.StartHolePunchEvt:
		d.RemoteAddrs = append([]string{}, detail.RemoteAddrs...)
		d.RTTMs = float64(detail.RTT) / float64(time.Millisecond)
	case *holepunch.HolePunchAttemptEvt:
		trace.Round = detail.Attempt
	case *holepunch.EndHolePunchEvt:
		trace.OK, trace.Error, trace.DurationMs = detail.Success, detail.Error, detail.EllapsedTime.Milliseconds()
		trace.Result = "failure"
		if trace.OK {
			trace.Result = "success"
		}
	case *holepunch.DirectDialEvt:
		trace.OK, trace.Error, trace.DurationMs = detail.Success, detail.Error, detail.EllapsedTime.Milliseconds()
		trace.Result = "failure"
		if trace.OK {
			trace.Result = "success"
		}
	case *holepunch.ProtocolErrorEvt:
		trace.Error, trace.Result = detail.Error, "failure"
	}
	return trace
}

// DialDiagnostic 职责：保留逐地址拨号证据；使用：direct_dial/relay_dial；边界：最终由 Tracer 有界裁剪，不改变拨号。
func DialDiagnostic(report DialReport) *mpAPI.TraceDiagnostic {
	d := &mpAPI.TraceDiagnostic{Targets: AddrStrings(report.Targets), ConnectedAddr: report.ConnectedAddr()}
	for _, entry := range report.AddrErrors {
		d.Errors = append(d.Errors, mpAPI.TraceAddrError{Addr: entry.Addr.String(), Error: entry.Err})
	}
	return d
}

// DialTrace 职责：构造一次直连或中继拨号的追踪记录；使用：成员控制器补齐房间和用户后投递。
// 边界：保留实际地址、耗时和逐地址错误，不触发新的拨号，原生打洞轮次另由 HolePunchTrace 记录。
func DialTrace(h *Host, remote peer.ID, stage string, report DialReport) mpAPI.LinkTraceRequest {
	diagnostic := DialDiagnostic(report)
	diagnostic.LocalPeerID, diagnostic.RemotePeerID = h.ID().String(), remote.String()
	diagnostic.AtMs = time.Now().UnixMilli()
	diagnostic.ListenAddrs, diagnostic.HostAddrs = AddrStrings(h.Network().ListenAddresses()), AddrStrings(h.Addrs())
	return mpAPI.LinkTraceRequest{Stage: stage, OK: report.Err == nil, Diagnostic: diagnostic,
		DurationMs: report.Duration.Milliseconds(), Addr: report.TraceAddr(), Error: report.ErrorText(mpConstant.TraceErrorMax),
		Detail: report.TargetsDetail(mpConstant.TraceDetailMax)}
}

// ObserveTrace 职责：将主观测或 TCP 恢复结果转为一次追踪记录；使用：控制器传入对应的传输说明和当前房间。
// 边界：主观测和恢复各自留痕，保留诊断附件，失败仅展示观测节点和拨号候选。
func ObserveTrace(roomID, label string, result ObserverResult) mpAPI.LinkTraceRequest {
	return mpAPI.LinkTraceRequest{RoomID: roomID, Stage: mpConstant.TraceObserve, OK: result.OK,
		Diagnostic: result.Diagnostic, DurationMs: result.Duration.Milliseconds(), Addr: result.Addr, Error: result.Err,
		Detail: label + " " + observeDetail(result)}
}

// 职责：构造观测详情；使用：ObserveTrace；边界：失败时限制候选地址文本长度。
func observeDetail(result ObserverResult) string {
	observer := "observer=" + result.Observer
	if result.Observer == "" {
		observer = "observer=无"
	}
	if result.OK {
		kind := ClassifyAddr(result.Addr)
		detail := observer + " observed=" + DescribeAddr(result.Addr)
		if kind != AddrPublic {
			detail += "（非公网观测，不能据此判断公网入站可达性或 UDP 阻断）"
		}
		return detail
	}
	return JoinLimited(observer+" 拨号地址：", result.Targets, ", ", mpConstant.TraceDetailMax)
}

// ObserveErrorText 职责：补齐观测节点错误说明；使用：网络诊断投影；边界：缺少节点身份时保留原错误。
func ObserveErrorText(result ObserverResult) string {
	if result.Observer == "" {
		return result.Err
	}
	return "观测节点 " + result.Observer + "：" + result.Err
}
