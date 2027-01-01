package multiplayer

// 文件职责：管理联机意图、重连退避和本机监听端口选择。
// 使用：控制器收到连接或断开意图后启动或结束当前循环，每轮会话重新核对拨号目标。
// 边界：按停止通道隔离重连代际，不持锁等待拨号、退避或关闭。

import (
	"errors"
	"fmt"
	"time"

	mpAPI "DysonSphereBox/apiDefinition/multiplayer"
	loggingConstant "DysonSphereBox/constant/logging"
	mpConstant "DysonSphereBox/constant/multiplayer"
	"DysonSphereBox/helper/multiplayer/link"
	"DysonSphereBox/helper/multiplayer/p2p"
	"DysonSphereBox/helper/multiplayer/socket"
	accountHelper "DysonSphereBox/helper/system/account"
)

// 职责：开始保持在线；使用：前端连接意图；边界：未登录直接拒绝，重复连接不启动第二个循环。
func (c *controller) connect() ActionResult {
	if accountHelper.Token() == "" {
		return ActionResult{Code: 7, Msg: "请先登录"}
	}
	c.mu.Lock()
	if c.wantOnline {
		c.mu.Unlock()
		return ActionResult{}
	}
	c.wantOnline = true
	c.lastErr = 0
	c.lastMessage = ""
	c.notice = nil
	c.connState = mpConstant.ConnConnecting
	stop := make(chan struct{})
	c.stopLoop = stop
	c.mu.Unlock()
	c.emit()
	go c.runLoop(stop)
	return ActionResult{}
}

// 职责：断开并停止重连；使用：主动断开与账号清理；边界：幂等，锁外关闭控制链路。
func (c *controller) disconnect() ActionResult {
	c.mu.Lock()
	if !c.wantOnline {
		c.mu.Unlock()
		return ActionResult{}
	}
	c.wantOnline = false
	close(c.stopLoop)
	sess := c.sess
	c.mu.Unlock()
	if sess != nil {
		sess.conn.Close()
	}
	return ActionResult{}
}

// 职责：维持控制链路；使用：每次 connect 启动的独立协程；边界：永久错误停止，已上线的会话重置退避。
func (c *controller) runLoop(stop chan struct{}) {
	backoff := time.Second
	for {
		online, code, permanent := c.runSession(stop)
		select {
		case <-stop:
			c.setOffline(stop, 0)
			return
		default:
		}
		if permanent {
			c.mu.Lock()
			if c.stopLoop == stop {
				c.wantOnline = false
			}
			c.mu.Unlock()
			c.setOffline(stop, code)
			return
		}
		if online {
			backoff = time.Second
		}
		c.mu.Lock()
		if c.stopLoop == stop {
			c.connState, c.lastErr = mpConstant.ConnReconnecting, code
		}
		c.mu.Unlock()
		c.emit()
		select {
		case <-stop:
			c.setOffline(stop, 0)
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, mpConstant.ReconnectMaxBackoff)
	}
}

// 职责：提交离线原因；使用：当前循环结束时；边界：旧停止通道不能覆盖新连接。
func (c *controller) setOffline(stop chan struct{}, code int) {
	c.mu.Lock()
	if c.stopLoop != stop {
		c.mu.Unlock()
		return
	}
	c.connState = mpConstant.ConnOffline
	if code != 0 {
		c.lastErr = code
	}
	c.mu.Unlock()
	c.emit()
}

// startHost 用持久化端口启动 host，端口不可用时先重试原端口，仍失败才换号。
// 职责：建立后续联机所需的数据面 host；使用：runSession 每次控制链路拨号前调用。
// 边界：同一端口重试 ListenPortRetries 次；只有连续失败才换号并写回，避免一次瞬时占用永久改掉用户端口。
// 逻辑流：1. 读取持久化端口 => 2. 原端口退避重试 => 3. 仍失败则换号并记录 => 4. 返回真实末次错误。
func (c *controller) startHost() (*p2p.Host, int, error) {
	port := p2p.ListenPort()
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		for retry := 0; retry < mpConstant.ListenPortRetries; retry++ {
			h, err := p2p.NewHost(port, nil)
			if err == nil && h != nil && p2p.HasIPv4QUIC(h) {
				if retry > 0 {
					go link.RecordState(loggingConstant.Warn, "host.port", "联机监听端口重试成功", "原端口曾被短暂占用，重试后仍在原端口监听",
						map[string]interface{}{"listenPort": port, "retries": retry})
				}
				return h, port, nil
			}
			if h != nil {
				_ = h.Close()
			}
			lastErr = err
			if lastErr == nil {
				lastErr = errors.New("本机未能建立 IPv4 QUIC 监听")
			}
			if retry+1 < mpConstant.ListenPortRetries {
				time.Sleep(mpConstant.ListenPortRetryDelay)
			}
		}
		// 最后一次尝试不再换号：保留原端口，交给下一次重连继续复用
		if attempt+1 >= 3 {
			break
		}
		previous := port
		port = p2p.NewRandomListenPort()
		go link.RecordState(loggingConstant.Warn, "host.port", "联机监听端口已更换", "原端口连续绑定失败，换号并写回配置",
			map[string]interface{}{"previousPort": previous, "listenPort": port, "error": link.ErrText(lastErr)})
	}
	return nil, 0, fmt.Errorf("libp2p 监听失败：%w", lastErr)
}

// resolveDialTarget 职责：获取本次控制链路拨号使用的地址与凭据；使用：runSession 每次拨号前调用；边界：始终从同一快照取地址和凭据，避免切换服务器时串用账号。
func (c *controller) resolveDialTarget() (string, string, error) {
	baseURL, token := accountHelper.CurrentServerDialCredentials()
	url, err := mpAPI.SocketURL(baseURL)
	if err != nil {
		return "", "", err
	}
	return url, token, nil
}

// setConnectionMessage 保存可向用户展示的失败原因。
// 职责：脱敏并限制最近连接错误摘要；使用：控制链路拨号、握手和断线失败时调用。
// 边界：只更新当前重连循环，旧循环不能覆盖新连接状态。
func (c *controller) setConnectionMessage(stop chan struct{}, message string) {
	message = socket.CleanConnectionMessage(message)
	c.mu.Lock()
	if c.stopLoop == stop {
		c.lastMessage = message
	}
	c.mu.Unlock()
}
