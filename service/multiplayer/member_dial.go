package multiplayer

// 文件职责：处理成员直连和中继尝试，保留最近一轮本地失败详情。
// 使用：成员链路状态机逐轮调用，结果用于选择连通、重试或失败。
// 边界：遵循既有中继回退策略与升级时限，取消后不再尝试下一条路径。

import (
	"errors"
	"strings"
	"time"

	mpConstant "DysonSphereBox/constant/multiplayer"
	"DysonSphereBox/helper/multiplayer/link"
	"DysonSphereBox/helper/multiplayer/p2p"
)

// establish 依次直连和指定中继；职责：有界等待原生升级；使用：状态机；边界：禁止中继回退时必须等到直连建立才能返回成功。
func (l *memberLink) establish() bool {
	l.mu.Lock()
	endpoint := l.endpoint
	l.attemptFresh = true
	l.mu.Unlock()
	info, err := link.AddrInfo(endpoint.PeerID, endpoint.Addrs)
	if err != nil {
		l.recordDial(link.DialRecord{Path: "direct", PeerID: endpoint.PeerID, Err: "房主地址无法解析：" + err.Error(),
			Targets: p2p.DescribeAddrs(endpoint.Addrs)})
		return false
	}
	report := link.DialDirect(l.ctx, l.sess.host, info, mpConstant.DirectDialTimeout)
	if report.Err == nil {
		l.traceDial(mpConstant.TraceDirectDial, report)
		l.recordDialReport("direct", info.ID.String(), report)
		return true
	}
	if l.ctx.Err() == nil {
		l.setDialErr(report.Err)
		l.recordDialReport("direct", info.ID.String(), report)
		l.traceDial(mpConstant.TraceDirectDial, report)
	}

	if l.ctx.Err() != nil || !l.sess.host.RelayEnabled() {
		return false
	}
	report = link.DialRelay(l.ctx, l.sess.host, info, mpConstant.DirectDialTimeout)
	l.traceDial(mpConstant.TraceRelayDial, report)
	l.recordDialReport("relay", info.ID.String(), report)
	if report.Err != nil {
		l.setDialErr(report.Err)
		return false
	}
	if l.sess.host.RelayFallback() {
		return true
	}
	// 仅协商模式等待库建立直接连接；窗口到期拆除本次受限连接，绝不开放游戏流。
	timer := time.NewTimer(mpConstant.DCUtRUpgradeTimeout)
	defer timer.Stop()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		if p2p.BestConn(l.sess.host, l.hostID, false) != nil {
			return true
		}
		select {
		case <-l.ctx.Done():
			return false
		case <-timer.C:
			for _, conn := range l.sess.host.Network().ConnsToPeer(l.hostID) {
				if conn.Stat().Limited || p2p.IsCircuit(conn.RemoteMultiaddr()) {
					_ = conn.Close()
				}
			}
			err := errors.New("原生 DCUtR 升级等待超时，服务器禁止中继游戏回退")
			l.setDialErr(err)
			l.recordDial(link.DialRecord{Path: "relay", PeerID: info.ID.String(), Err: err.Error()})
			return false
		case <-ticker.C:
		}
	}
}

// 职责：组织一次直连或中继拨号记录；使用：实际拨号结束时；边界：这两条路径不带打洞轮次。
func (l *memberLink) recordDialReport(path, peerID string, report p2p.DialReport) {
	record := link.DialRecord{Path: path, PeerID: peerID}
	record.ApplyReport(report)
	l.recordDial(record)
}

// 职责：保存最近一次拨号错误；使用：失败时记录；边界：只更新本机分类依据，不直接上报。
func (l *memberLink) setDialErr(err error) {
	l.mu.Lock()
	l.lastDialErr = err
	l.mu.Unlock()
}

// maxDetailLines 职责：links[].detail 保留的记录条数；使用：recordDial；边界：只保留本轮尝试（直连 + 中继）的最近几条，每条可含多行地址。
const maxDetailLines = 4

// 职责：维护本轮拨号详情；使用：实际拨号或本地前置检查结束时，把诊断记录交给日志回调。
// 边界：detail 只进前端投影，不进 link.report；一轮尝试的失败逐条累积，新一轮的第一条失败替换旧内容；成功不改 detail；日志写入放到独立 goroutine，不阻塞状态机。
func (l *memberLink) recordDial(record link.DialRecord) {
	record.Role, record.RoomID, record.PeerUserID = link.DialRoleMember, l.roomID, l.hostUserID
	go l.c.opts.logDial(record)
	if record.OK {
		return
	}
	l.mu.Lock()
	if l.attemptFresh {
		l.detailLines, l.attemptFresh = nil, false
	}
	l.detailLines = append(l.detailLines, record.Text())
	if len(l.detailLines) > maxDetailLines {
		l.detailLines = l.detailLines[len(l.detailLines)-maxDetailLines:]
	}
	l.detail = strings.Join(l.detailLines, "\n")
	l.mu.Unlock()
	l.c.emit()
}
