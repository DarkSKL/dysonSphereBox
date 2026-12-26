package multiplayer

// 文件职责：编排当前会话的地址观测、网卡检测和上报。
// 使用：会话上线时启动，首个成功回复解除建房等待。
// 边界：只在原有时机检测和上报，不改变地址筛选、观测超时或停止条件。

import (
	"context"
	"slices"
	"time"

	mpAPI "DysonSphereBox/apiDefinition/multiplayer"
	mpConstant "DysonSphereBox/constant/multiplayer"
	"DysonSphereBox/helper/multiplayer/p2p"

	"github.com/libp2p/go-libp2p/core/event"
	"github.com/libp2p/go-libp2p/core/network"
)

// addrLoop 观测地址、上报 peer.addrs，并在网卡或 libp2p 地址变化时重报。
// 职责：收集可达地址并按变化上报；使用：会话上线后独立执行；边界：每会话只检查一次防火墙，观测保留冷却与取消条件。
func (c *controller) addrLoop(sess *session) {
	// 会话关闭立即取消观测和地址上报，避免旧 host 继续拨号或覆盖新会话诊断。
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-sess.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	firewallCh := make(chan bool, 1)
	go func() { firewallCh <- c.opts.firewall() }()
	firewall, firewallKnown := true, false
	var last p2p.Report
	reported := false
	// lastObserve 限制断线事件触发的观测重建频率。观测轮次会主动关闭并重建
	// observer 连接，不能在一连串 connectedness 事件中递归重建。
	var lastObserve time.Time
	report := func(observe bool) {
		if observe {
			if !lastObserve.IsZero() && time.Since(lastObserve) < 15*time.Second {
				observe = false
			} else {
				lastObserve = time.Now()
			}
		}
		if observe {
			observed, results := c.opts.observe(ctx, sess.host, sess.info.Observers, c.opts.observeTimeout)
			sess.host.SetObservedAddrs(sess.info.Observers, observed)
			c.mu.Lock()
			if c.sess != sess || ctx.Err() != nil {
				c.mu.Unlock()
				return
			}
			sess.observed = observed
			sess.observeResults = results
			c.mu.Unlock()
			c.traceObserve(sess, results)
		}
		if !firewallKnown {
			select {
			case firewall = <-firewallCh:
			case <-sess.stop:
				return
			}
			firewallKnown = true
		}
		c.mu.Lock()
		observed := sess.observed
		c.mu.Unlock()
		current := p2p.Collect(sess.host, observed, firewall, c.opts.keepLoopback, sess.autoNATReachability)
		c.mu.Lock()
		sess.report = current
		c.mu.Unlock()
		if reported && slices.Equal(current.Addrs, last.Addrs) && current.Net == last.Net {
			return
		}
		reply, err := sess.conn.Request(ctx, mpConstant.OpPeerAddrs,
			mpAPI.PeerAddrsRequest{Addrs: current.Addrs, Net: current.Net})
		if err == nil && reply.Code == 0 {
			last, reported = current, true
			sess.reportOnce.Do(func() { close(sess.firstReport) })
		}
		c.emit()
	}
	report(true)

	sub, err := sess.host.EventBus().Subscribe([]interface{}{new(event.EvtLocalAddressesUpdated), new(event.EvtLocalReachabilityChanged), new(event.EvtPeerConnectednessChanged)})
	var updates <-chan interface{}
	if err == nil {
		defer sub.Close()
		updates = sub.Out()
	}
	signature := p2p.InterfaceSignature()
	ticker := time.NewTicker(mpConstant.NetworkCheckInterval)
	defer ticker.Stop()
	for {
		select {
		case <-sess.stop:
			return
		case raw, open := <-updates:
			if !open {
				updates = nil
				continue
			}
			if evt, ok := raw.(event.EvtLocalReachabilityChanged); ok {
				sess.autoNATReachability = p2p.AutoNATText(evt.Reachability)
			} else if evt, ok := raw.(event.EvtPeerConnectednessChanged); ok && evt.Connectedness == network.NotConnected && p2p.ObserverPeer(sess.info.Observers, evt.Peer) {
				// observedaddrs.Manager 在连接断开时立即移除该连接贡献的
				// observed 地址。仅在 observer 断线时重观测，且由 15s 冷却
				// 保证有界，避免高频重建冲掉最后候选。
				report(true)
			}
			if _, ok := raw.(event.EvtPeerConnectednessChanged); !ok {
				report(false)
			}
		case <-sess.host.RelayUpdates():
			report(false)
		case <-ticker.C:
			next := p2p.InterfaceSignature()
			if next != signature {
				signature = next
				c.mu.Lock()
				if c.room != nil && c.room.hostForwarder != nil {
					c.room.hostForwarder.ClearTargets()
				}
				c.mu.Unlock()
				report(true)
			} else if p2p.ObserverDisconnected(sess.host, sess.info.Observers) {
				report(true)
			} else if time.Since(lastObserve) >= 5*time.Minute {
				// NAT 映射变化未必伴随网卡事件；低频刷新 identify 的
				// observed 地址，避免长期使用旧映射。
				report(true)
			} else if !reported {
				report(false)
			}
		}
	}
}
