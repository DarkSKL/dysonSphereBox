package forward

// 文件职责：处理已有连接上的转发流握手及双向 TCP 复制。
// 使用：成员侧 TCP 和 UDP 共用开流握手，房主与成员共用 TCP 半关闭流程。
// 边界：只使用已授权的现有连接，不发起拨号，不分配端口或管理 UDP 会话。

import (
	"context"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	mpConstant "DysonSphereBox/constant/multiplayer"
	"DysonSphereBox/helper/multiplayer/p2p"

	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/protocol"
)

// openStream 在已有连接上打开转发 stream 并完成握手。
// 职责：成员侧写握手头、读状态字节；使用：LocalForwarder；边界：不主动拨号（WithNoDial），链路由 link 包维护。
func openStream(ctx context.Context, host *p2p.Host, hostID peer.ID, id protocol.ID, header Header) (network.Stream, byte, error) {
	if !host.Gater.Allowed(hostID) || p2p.BestConn(host, hostID, host.RelayFallback()) == nil {
		return nil, mpConstant.StatusUnauthorized, fmt.Errorf("游戏链路未授权或仅允许直接连接")
	}
	if host.RelayFallback() {
		ctx = network.WithAllowLimitedConn(ctx, "relay-game")
	}
	ctx, cancel := context.WithTimeout(network.WithNoDial(ctx, "forward"), mpConstant.HandshakeTimeout)
	defer cancel()
	stream, err := host.NewStream(ctx, hostID, id)
	if err != nil {
		return nil, 0, err
	}
	_ = stream.SetDeadline(time.Now().Add(mpConstant.HandshakeTimeout))
	if err := WriteHeader(stream, header); err != nil {
		_ = stream.Reset()
		return nil, 0, err
	}
	var status [1]byte
	if _, err := io.ReadFull(stream, status[:]); err != nil {
		_ = stream.Reset()
		return nil, 0, err
	}
	_ = stream.SetDeadline(time.Time{})
	return stream, status[0], nil
}

// Pipe 在 stream 与 TCP 连接之间双向对拷。
// 职责：一侧 EOF 时对另一侧 CloseWrite，两侧结束后关闭，出错时 Reset；使用：房主与成员 TCP 转发；边界：阻塞直到两侧都结束。
func Pipe(stream network.Stream, conn *net.TCPConn) {
	pipeTCP(stream, conn, conn)
}

// pipeTCP 双向转发 TCP；职责：集中处理半关闭和错误；使用：成员可观察写入游戏的字节；边界：目标 writer 必须将数据写入 conn。
func pipeTCP(stream network.Stream, conn *net.TCPConn, gameWriter io.Writer) {
	var wait sync.WaitGroup
	var failed sync.Once
	fail := func() { failed.Do(func() { _ = stream.Reset(); _ = conn.Close() }) }
	wait.Add(2)
	go func() {
		defer wait.Done()
		if _, err := io.Copy(gameWriter, stream); err != nil {
			fail()
			return
		}
		_ = conn.CloseWrite()
	}()
	go func() {
		defer wait.Done()
		if _, err := io.Copy(stream, conn); err != nil {
			fail()
			return
		}
		_ = stream.CloseWrite()
	}()
	wait.Wait()
	_ = stream.Close()
	_ = conn.Close()
}
